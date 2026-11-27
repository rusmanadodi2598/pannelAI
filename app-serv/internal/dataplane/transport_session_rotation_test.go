// Package dataplane routes a client request through the gateway: it resolves the
// model string, picks an upstream endpoint and key, translates the wire format,
// and performs the outbound call.
//
// @file      internal/dataplane/transport_session_rotation_test.go
// @for       The one replay the transport allows when a connector rotates the session an upstream spent.
// @uses      context, io, net/http, net/http/httptest, sync, testing, internal/provider, internal/registry.
// @reason    The free tier counts its quota per session, and the entry allows a single attempt, so the ordinary retry budget would never ask again. The replay has to carry a different session and take that session's slot, or the lane stays parked for a conversation's share even though a fresh identity answers.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-11-23
package dataplane

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/provider"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/registry"
)

// rotatingSessionConnector presents one session until a refusal it owns rotates
// it, and records the keys the transport asked for so the slot move is visible.
type rotatingSessionConnector struct {
	provider.Base

	url     string
	mu      sync.Mutex
	session string
	keys    []string
	rotated int
}

func (c *rotatingSessionConnector) Endpoint(provider.Request, provider.Credential) (string, error) {
	return c.url, nil
}

func (c *rotatingSessionConnector) ApplyAuth(req *http.Request, _ provider.Credential) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	req.Header.Set("x-session", c.session)
	return nil
}

func (c *rotatingSessionConnector) SessionKey(provider.Request) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keys = append(c.keys, c.session)
	return c.session
}

func (c *rotatingSessionConnector) RotateSession(provider.Request, provider.Failure) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rotated > 0 {
		return false
	}
	c.rotated++
	c.session = "fresh"
	return true
}

// TestTransportReplaysASpentSessionOnce pins the rotation: a refusal the
// connector owns is replayed once even on a single-attempt entry, the replay
// carries the fresh session, and the slot is taken again under it.
func TestTransportReplaysASpentSessionOnce(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("x-session"))
		first := len(seen) == 1
		mu.Unlock()
		if first {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached."}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"PONG"}}]}`)
	}))
	t.Cleanup(server.Close)

	connector := &rotatingSessionConnector{
		Base:    provider.Base{ID: "session-test", Auth: "none", Format: "openai"},
		url:     server.URL,
		session: "spent",
	}
	connectors, err := provider.NewConnectors(provider.DefaultFactory, connector)
	if err != nil {
		t.Fatalf("NewConnectors() error = %v", err)
	}
	transport, err := NewTransport(TransportDeps{Connectors: connectors, Client: server.Client()})
	if err != nil {
		t.Fatalf("NewTransport() error = %v", err)
	}
	upstream, err := transport.Do(context.Background(), Call{
		Provider:   registry.Provider{ID: "session-test", Transport: registry.Transport{Retry: registry.Retry{DefaultAttempts: 1}}},
		Model:      registry.Model{ID: "free"},
		Body:       []byte(`{"model":"session-test/free"}`),
		Credential: provider.NoCredential("ep_1"),
	})
	if err != nil {
		t.Fatalf("Do() error = %v, want the replayed answer", err)
	}
	defer func() {
		// reason: the body is read in full below.
		_ = upstream.Body.Close()
	}()
	answer, readErr := io.ReadAll(upstream.Body)
	if readErr != nil {
		t.Fatalf("reading the answer: %v", readErr)
	}
	if string(answer) != `{"choices":[{"message":{"content":"PONG"}}]}` {
		t.Fatalf("answer = %q, want the served body", string(answer))
	}
	mu.Lock()
	got := append([]string(nil), seen...)
	mu.Unlock()
	if len(got) != 2 || got[0] != "spent" || got[1] != "fresh" {
		t.Fatalf("sessions presented = %q, want the spent one then the fresh one", got)
	}
	connector.mu.Lock()
	keys := append([]string(nil), connector.keys...)
	connector.mu.Unlock()
	if len(keys) != 2 || keys[0] != "spent" || keys[1] != "fresh" {
		t.Fatalf("session slots = %q, want the replay to take the fresh session's slot", keys)
	}
}

// TestTransportDoesNotReplayASpentSessionTwice pins the bound: the connector
// rotates once, and a second refusal is the answer rather than another attempt.
func TestTransportDoesNotReplayASpentSessionTwice(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached."}}`)
	}))
	t.Cleanup(server.Close)

	connector := &rotatingSessionConnector{
		Base:    provider.Base{ID: "session-test", Auth: "none", Format: "openai"},
		url:     server.URL,
		session: "spent",
	}
	connectors, err := provider.NewConnectors(provider.DefaultFactory, connector)
	if err != nil {
		t.Fatalf("NewConnectors() error = %v", err)
	}
	transport, err := NewTransport(TransportDeps{Connectors: connectors, Client: server.Client()})
	if err != nil {
		t.Fatalf("NewTransport() error = %v", err)
	}
	_, err = transport.Do(context.Background(), Call{
		Provider:   registry.Provider{ID: "session-test", Transport: registry.Transport{Retry: registry.Retry{DefaultAttempts: 3}}},
		Model:      registry.Model{ID: "free"},
		Body:       []byte(`{"model":"session-test/free"}`),
		Credential: provider.NoCredential("ep_1"),
	})
	if err == nil {
		t.Fatal("Do() succeeded, want the second refusal after one rotation")
	}
	if requests != 2 {
		t.Fatalf("upstream requests = %d, want exactly two (the call and its one replay)", requests)
	}
}
