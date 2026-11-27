// Package provider defines the plugin seam between the gateway core and one
// upstream provider.
//
// @file      internal/provider/opencode_session_store_test.go
// @for       The session store's reuse window, identity key, and bound.
// @uses      fmt, net/http, testing, time, internal/registry.
// @reason    The upstream accounts free quota per session, and the id this port used to derive from a digest was refused even from the native CLI. The store has to answer the same session to SessionKey and ApplyAuth until the window closes, answer different sessions to different identities, and rotate when the window passes; those are the three properties that keep the lane from presenting a spent id forever.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-11-23
package provider

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/registry"
)

// newSessionStore is a store with no history, so one test's identities cannot
// answer another's.
func newSessionStore() *openCodeSessionStore {
	return &openCodeSessionStore{entries: make(map[string]openCodeSessionEntry)}
}

// TestOpenCodeSessionStore_ReusesUntilTheWindowCloses pins the stable half of
// the rule and the rotation: the same identity presents one session for the
// whole window, and a fresh one after it.
func TestOpenCodeSessionStore_ReusesUntilTheWindowCloses(t *testing.T) {
	store := newSessionStore()
	now := time.UnixMilli(1_800_000_000_000)
	first := store.sessionAt("cli", "ep-1", now)
	if !OpenCodeSessionRE.MatchString(first) {
		t.Fatalf("sessionAt() = %q, want the canonical shape", first)
	}
	if got := store.sessionAt("cli", "ep-1", now.Add(openCodeSessionTTL-time.Second)); got != first {
		t.Fatalf("sessionAt() inside the window = %q, want the stored %q", got, first)
	}
	rotated := store.sessionAt("cli", "ep-1", now.Add(openCodeSessionTTL))
	if rotated == first {
		t.Fatal("sessionAt() after the window reused the spent session")
	}
	if !OpenCodeSessionRE.MatchString(rotated) {
		t.Fatalf("the rotated session = %q, want the canonical shape", rotated)
	}
}

// TestOpenCodeSessionStore_KeysByClientAndEndpoint pins that one identity's
// session is never handed to another: the client tool and the endpoint are both
// part of the key, exactly as they are part of the reference's store.
func TestOpenCodeSessionStore_KeysByClientAndEndpoint(t *testing.T) {
	store := newSessionStore()
	now := time.UnixMilli(1_800_000_000_000)
	base := store.sessionAt("cli", "ep-1", now)
	otherEndpoint := store.sessionAt("cli", "ep-2", now)
	otherClient := store.sessionAt("desktop", "ep-1", now)
	if base == otherEndpoint || base == otherClient || otherEndpoint == otherClient {
		t.Fatalf("distinct identities shared a session: %q, %q, %q", base, otherEndpoint, otherClient)
	}
}

// TestOpenCodeSessionStore_StaysBounded pins the cap: a process that sees many
// endpoints must not keep every identity's session forever.
func TestOpenCodeSessionStore_StaysBounded(t *testing.T) {
	store := newSessionStore()
	now := time.UnixMilli(1_800_000_000_000)
	for index := 0; index < openCodeSessionMaxEntries+50; index++ {
		store.sessionAt("cli", fmt.Sprintf("ep-%d", index), now)
	}
	if len(store.entries) > openCodeSessionMaxEntries {
		t.Fatalf("stored sessions = %d, want at most %d", len(store.entries), openCodeSessionMaxEntries)
	}
}

// TestOpenCodeFreshSession_IsCanonicalAndUnique pins the decision route's
// generator: it writes the same shape as the free lane and does not remember
// the value, which is what the reference's per-call `generateSessionId` does.
func TestOpenCodeFreshSession_IsCanonicalAndUnique(t *testing.T) {
	first := OpenCodeFreshSession()
	second := OpenCodeFreshSession()
	if !OpenCodeSessionRE.MatchString(first) || !OpenCodeSessionRE.MatchString(second) {
		t.Fatalf("fresh sessions = %q, %q, want the canonical shape", first, second)
	}
	if first == second {
		t.Fatal("two fresh sessions are identical, want distinct ids")
	}
}

// TestOpenCodeRotateSession_ForgetsOnlyASpentFreeSession pins the trigger: the
// free tier's own wording names the session as the spent unit, while a bare
// throttle belongs to the endpoint and must keep the policy's answer.
func TestOpenCodeRotateSession_ForgetsOnlyASpentFreeSession(t *testing.T) {
	connector := NewOpenCode(opencodeEntry("https://opencode.ai", "openai"))
	req := Request{Provider: connector.entry, Credential: NoCredential("rotate-ep")}
	first := OpenCodeSessionFor("cli", "rotate-ep")
	spent := Failure{
		Status: http.StatusTooManyRequests,
		Body:   []byte(`{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached."}}`),
	}
	if !connector.RotateSession(req, spent) {
		t.Fatal("RotateSession() = false, want the spent free session forgotten")
	}
	if next := OpenCodeSessionFor("cli", "rotate-ep"); next == first {
		t.Fatal("the spent session was presented again")
	}
	second := OpenCodeSessionFor("cli", "rotate-ep")
	throttle := Failure{Status: http.StatusTooManyRequests, Body: []byte(`{"message":"under heavy load"}`)}
	if connector.RotateSession(req, throttle) {
		t.Fatal("RotateSession() rotated on a throttle that is not the session's")
	}
	if got := OpenCodeSessionFor("cli", "rotate-ep"); got != second {
		t.Fatal("a throttle dropped the session")
	}
}

// TestOpenCodeRotateSession_LeavesAKeyedLaneAlone pins the other side: a lane
// billed to a key presents no session, so there is nothing to forget.
func TestOpenCodeRotateSession_LeavesAKeyedLaneAlone(t *testing.T) {
	keyed := opencodeEntry("https://opencode.ai", "openai")
	keyed.ID = "opencode-go"
	keyed.NoAuth = false
	keyed.AuthType = registry.AuthAPIKey
	keyed.Transport.NoAuth = false
	connector := NewOpenCode(keyed)
	req := Request{Provider: keyed, Credential: StaticKey("rotate-key-ep", "key-1", "sk-secret")}
	if connector.RotateSession(req, Failure{Status: http.StatusTooManyRequests, Body: []byte("FreeUsageLimitError")}) {
		t.Fatal("a keyed lane rotated a session it does not present")
	}
}
