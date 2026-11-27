// Package dataplane routes a client request through the gateway: it resolves the
// model string, picks an upstream endpoint and key, translates the wire format,
// and performs the outbound call.
//
// @file      internal/dataplane/proxy_route_client_test.go
// @for       The client-selection rules of the pool walk: when a connector's shaped client is used, and when the plain proxy route must win.
// @uses      context, errors, io, net/http, net/http/httptest, net/url, strings, testing.
// @reason    A shaped client carries no Proxy function, so consulting it for an http target would dial past the pool. The rule is one branch in the walk but a silent egress bypass if it regresses, so it is pinned apart from the walk's failover tests.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-11-23
package dataplane

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// recordingShaper records whether ShapeClient was consulted, which is what the
// http-target rule is about: there is no handshake to shape, and the shaped
// client would dial past the pool.
type recordingShaper struct{ calls int }

func (s *recordingShaper) ShapeClient(*http.Client, *url.URL) (*http.Client, error) {
	s.calls++
	return nil, errors.New("the shaper must not be consulted for an http target")
}

func TestProxyDialer_DoesNotShapeAnHTTPTarget(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "shared")
	}))
	defer server.Close()

	shaper := &recordingShaper{}
	dialer := &ProxyDialer{client: server.Client()}
	request, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL+"/x", strings.NewReader("body"))
	response, err := dialer.Do(context.Background(), request, "", shaper)
	if err != nil {
		t.Fatalf("Do() error = %v, want the plain route", err)
	}
	_ = response.Body.Close()
	if shaper.calls != 0 {
		t.Fatalf("ShapeClient() calls = %d, want none for an http target", shaper.calls)
	}
}
