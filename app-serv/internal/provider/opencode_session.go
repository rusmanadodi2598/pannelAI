// Package provider defines the plugin seam between the gateway core and one
// upstream provider.
//
// @file      internal/provider/opencode_session.go
// @for       The canonical OpenCode session identity a free-tier request carries, and the store that rotates it.
// @uses      crypto/rand, crypto/sha256, fmt, net/http, regexp, strings, sync, sync/atomic, time.
// @reason    The free tier refuses any value that is not the CLI's own canonical shape, and it accounts free quota per session: the digest-derived id this port used to present was refused with a retry-after of roughly 50,000 seconds even from the native CLI (measured 2026-11-23), so a session that is stable forever is a session that can be burned forever. One identity still presents one session, as the CLI does, but the store forgets it after the reference's two-hour window and the next request mints a fresh one; a refusal that names the spent free usage forgets it sooner, so one exhausted conversation does not park the lane for the rest of the window. The twelve hex characters decode as `~(time*0x1000 + counter)`; the counter stays at the small value the CLI sends, and the time is the mint's own clock rather than a digest, which is what the CLI itself writes.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     util
// @stability stable
// @since     2026-09-21
package provider

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// OpenCodeSessionRE is the session shape the upstream accepts:
// `ses_` followed by twelve lowercase hex digits and fourteen base62
// characters (the reference's own OPENCODE_SESSION_RE). Any other
// value is refused with 403, so the connector mints only this shape.
var OpenCodeSessionRE = regexp.MustCompile(`^ses_[0-9a-f]{12}[0-9A-Za-z]{14}$`)

// base62Alphabet is the reference's alphabet, in its order.
const base62Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// openCodeGenericClient is what the reference substitutes when no client tool
// names itself, so a session minted for an anonymous client is a different
// identity from one minted for a named one.
const openCodeGenericClient = "generic"

// openCodeIDSuffixLen is the base62 identity tail of an OpenCode id: fourteen
// characters taken from the session's random bytes.
const openCodeIDSuffixLen = 14

// openCodeSessionTTL is how long one identity keeps its session before the
// store mints another. It matches the reference's session store window: long
// enough that a conversation reuses one session the way the CLI does, short
// enough that a session the upstream spends is not presented forever.
const openCodeSessionTTL = 2 * time.Hour

// openCodeSessionMaxEntries bounds the store so a long-lived process with many
// endpoints cannot accumulate identities without limit.
const openCodeSessionMaxEntries = 1024

// openCodeSessionEntry is one identity's current session and when it was
// minted. lastUsed is not tracked: the TTL starts at the mint, so a busy
// identity rotates on the same schedule as an idle one.
type openCodeSessionEntry struct {
	id     string
	minted time.Time
}

// openCodeSessionStore is the process-wide memory the connector consults. A
// connector may not keep per-request state on itself, and the session has to be
// the same value for SessionKey and ApplyAuth across two calls, so the memory
// lives here behind one lock.
type openCodeSessionStore struct {
	mu      sync.Mutex
	entries map[string]openCodeSessionEntry
}

// openCodeSessions is the one store the free lane and the decision route share,
// so a session is never minted twice for one identity.
var openCodeSessions = &openCodeSessionStore{entries: make(map[string]openCodeSessionEntry)}

// OpenCodeSessionFor presents the session belonging to one client tool on one
// endpoint, which is the pair the reference keys its own store by. The same
// pair answers the same session until the TTL expires, so the header ApplyAuth
// writes and the key the transport serializes on agree by construction.
func OpenCodeSessionFor(clientTool, endpointID string) string {
	return openCodeSessions.sessionAt(openCodeClientTool(clientTool), endpointID, time.Now())
}

// OpenCodeFreshSession mints a session without remembering it. The decision
// route uses it because the reference mints a fresh one per decision call,
// where the lane presents a credential and the session is not the quota key.
func OpenCodeFreshSession() string {
	return openCodeMintSession(time.Now())
}

// openCodeFreeUsageLimit is the wording the free tier uses when a session's
// allowance is spent, measured 2026-11-23. The refusal belongs to the session,
// not the endpoint: the same address serves a fresh session, so forgetting the
// spent one is the remedy rather than parking the lane as if the provider were
// out of quota for everyone.
var openCodeFreeUsageLimit = regexp.MustCompile(`(?i)FreeUsageLimitError|free usage limit reached`)

// RotateSession implements provider.SessionRotator. Only a refusal that names
// the spent free usage rotates: a bare throttle belongs to the endpoint and must
// keep the retry policy's answer. A lane that presents no session has nothing to
// forget.
func (c *OpenCode) RotateSession(req Request, failure Failure) bool {
	if !c.presentsSession(req) || failure.Status != http.StatusTooManyRequests {
		return false
	}
	if !openCodeFreeUsageLimit.Match(failure.Body) {
		return false
	}
	return OpenCodeRotateSession(c.clientValueFor(c.entryFor(req)), req.Credential.EndpointID())
}

// OpenCodeRotateSession forgets one identity's session and reports whether one
// was stored. A refusal that arrives with nothing stored is not the session's,
// which is how the caller tells a spent identity from a spent endpoint.
func OpenCodeRotateSession(clientTool, endpointID string) bool {
	return openCodeSessions.forget(openCodeClientTool(clientTool), endpointID)
}

// sessionAt answers the session for one identity at a given instant, minting
// one when the stored session is absent or past the TTL. The clock is a
// parameter so the rotation rule is testable without waiting two hours.
func (s *openCodeSessionStore) sessionAt(clientTool, endpointID string, now time.Time) string {
	key := clientTool + "\x00" + endpointID
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, ok := s.entries[key]; ok && now.Sub(entry.minted) < openCodeSessionTTL {
		return entry.id
	}
	if len(s.entries) >= openCodeSessionMaxEntries {
		s.prune(now)
	}
	id := openCodeMintSession(now)
	s.entries[key] = openCodeSessionEntry{id: id, minted: now}
	return id
}

// prune drops expired identities first, then the arbitrary ones a map
// iteration offers, so an insertion at the cap always finds room.
func (s *openCodeSessionStore) prune(now time.Time) {
	for key, entry := range s.entries {
		if now.Sub(entry.minted) >= openCodeSessionTTL {
			delete(s.entries, key)
		}
	}
	for key := range s.entries {
		if len(s.entries) < openCodeSessionMaxEntries {
			return
		}
		delete(s.entries, key)
	}
}

// forget drops one identity's entry, so the next lookup mints a fresh session.
func (s *openCodeSessionStore) forget(clientTool, endpointID string) bool {
	key := clientTool + "\x00" + endpointID
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.entries[key]
	delete(s.entries, key)
	return ok
}

// openCodeSessionFallback orders the ids minted when crypto/rand is unavailable.
// It is a counter, not a source of secrecy: a session only has to look canonical.
var openCodeSessionFallback uint64

// openCodeMintSession builds one canonical id: the mint's 36-bit millisecond
// clock descending with the counter the CLI sends, plus fourteen base62
// characters of random identity.
func openCodeMintSession(now time.Time) string {
	clock := uint64(now.UnixMilli()) & openCodeIDTimeMask
	var tail [openCodeIDSuffixLen]byte
	if _, err := rand.Read(tail[:]); err != nil {
		digest := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%d", now.UnixNano(), atomic.AddUint64(&openCodeSessionFallback, 1))))
		copy(tail[:], digest[:openCodeIDSuffixLen])
	}
	return "ses_" + openCodeDescendingHex(clock, 1) + base62(tail[:])
}

// openCodeClientTool normalises an unnamed client to the reference's placeholder.
func openCodeClientTool(clientTool string) string {
	if strings.TrimSpace(clientTool) == "" {
		return openCodeGenericClient
	}
	return clientTool
}

// base62 maps each byte into the alphabet by remainder, which is the reference's
// own reduction and needs no rejection sampling: the goal is a canonical-looking
// identity, not a uniform draw.
func base62(bytes []byte) string {
	out := make([]byte, len(bytes))
	for index, value := range bytes {
		out[index] = base62Alphabet[int(value)%len(base62Alphabet)]
	}
	return string(out)
}
