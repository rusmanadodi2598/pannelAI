// Package provider defines the plugin seam between the gateway core and one
// upstream provider.
//
// @file      internal/provider/plugin.go
// @for       The Plugin interface and the outcome a connector reports back to the core.
// @uses      fmt, net/http, net/url, time.
// @reason    Every provider differs in how it connects: some take an API key, some an OAuth flow, some need no credential, and some accept both.
//
//	The core must not learn those differences, or a fix for one
//	provider becomes a change to shared code. A connector per provider
//	keeps the difference inside one package, which is what makes a
//	provider patchable in isolation and a new provider addable without
//	touching the core. The credential and request shapes live in
//	plugin_credential.go and plugin_request.go, and the shared defaults
//	in plugin_base.go, for the AGENTS.md §1.1 budget.
//
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     domain
// @stability stable
// @since     2026-09-17
package provider

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Plugin is what a provider package implements. One connector binds to exactly
// one provider id and owns every choice that is specific to it: how to
// authenticate, which URL to call, and how to interpret what comes back.
//
// A connector is constructed once at boot and shared by concurrent requests, so
// an implementation MUST be safe for concurrent use and MUST NOT keep
// per-request state on itself.
type Plugin interface {
	// ProviderID is the registry id this connector handles. It is how the
	// registry finds the connector, so it must match the embedded entry exactly.
	ProviderID() string

	// AuthType reports how this provider authenticates. A provider that accepts
	// both a key and a flow reports the one its endpoint uses by default; the
	// endpoint's own auth type always wins at call time.
	AuthType() string

	// Endpoint returns the absolute URL to call for this request. A provider
	// with several regional hosts or a suffix rule decides that here, which is
	// why the core never builds a URL itself.
	Endpoint(req Request, cred Credential) (string, error)

	// ApplyAuth places the credential on the request. It is the only place that
	// knows which header this provider reads and in what scheme, which is the
	// whole reason the core does not hardcode a bearer token.
	ApplyAuth(req *http.Request, cred Credential) error

	// DecodeUsage extracts accounting from a response the connector already
	// understands. Returning a zero Usage means the connector could not tell,
	// which is not an error.
	DecodeUsage(status int, header http.Header) Usage

	// ShouldRetry reports whether an upstream outcome is worth another attempt
	// against the same target, and how long to wait. The core handles moving to
	// the next endpoint; this decides whether the same one deserves a retry.
	ShouldRetry(status int, header http.Header) RetryDecision
}

// Transformer is the optional seam a connector implements when a provider needs
// the outbound request rewritten before it is sent (a required field, a decoy the
// upstream gates on, a field renamed for the wire). It is a separate interface
// rather than more methods on Plugin so a connector that needs none is unchanged:
// the core type-asserts for it, and a connector that does not implement it keeps
// the pass-through behaviour every provider had before.
//
// An implementation must be safe for concurrent use and must not keep
// per-request state, exactly as Plugin requires: it is built once at boot.
type Transformer interface {
	// TransformRequest rewrites the outbound request into the shape this
	// provider accepts. It receives the body after translation, so it may
	// adjust members but must not reinterpret the wire format.
	//
	// Returning an error refuses the call before anything is sent, which is the
	// right answer for a body the connector cannot read.
	TransformRequest(req *Request) error
}

// StreamForcer is the optional seam a connector implements when a provider
// refuses a non-streaming request. The core reads it to decide that a client
// which asked for one JSON body has to be served from a stream instead, which is
// a decision only the core can act on: it owns how the answer is read.
//
// Declaring it is enough for a provider whose only requirement is the stream
// flag, because the core forces that itself. A provider that needs more of its
// body rewritten also implements Transformer.
type StreamForcer interface {
	// ForcesStream reports whether this provider refuses a non-streaming
	// request.
	ForcesStream() bool
}

// SessionSerializer is the optional seam a connector implements when its
// upstream counts a session's concurrent usage: the connector knows which
// session a call presents, and the transport runs one call at a time for that
// session rather than letting parallel requests stack upstream and be released
// together. The refusal an overloaded lane answers with is a separate question:
// for OpenCode's free tier it is keyed on the egress address, not the session
// (SPEC-API-001 §7.11). A connector that declares none is unchanged, exactly as
// with the other optional seams.
//
// An implementation must be safe for concurrent use and must not keep
// per-request state, as Plugin requires: the session is a pure function of the
// request's endpoint and the client identity its entry declares.
type SessionSerializer interface {
	// SessionKey answers the session one call belongs to. An empty string
	// means the call carries no session identity and needs no serialization,
	// which is the safe answer for a request the connector cannot name a
	// session for.
	SessionKey(req Request) string
}

// SessionRotator is the optional seam for a connector whose session is itself a
// quota key: when the upstream says the session's allowance is spent, the
// connector forgets it and the transport replays the request once with a fresh
// identity. A connector that keeps no session, or whose lane is billed to a key,
// reports false and the refusal stands.
type SessionRotator interface {
	RotateSession(req Request, failure Failure) bool
}

// TransportShaper is the optional seam for an upstream that gates on the TLS
// ClientHello, which no header can reproduce. The core hands the shared guarded
// client and the route's proxy (nil for direct); the connector returns a client
// whose handshake presents the expected identity. It MUST keep the base dialer
// and redirect policy, or the egress allowlist is left behind, and it must be
// safe for concurrent use with no per-request state, as Plugin requires. A
// tunnel it opens itself reports a proxy refusal as *ProxyTunnelError, or the
// walk cannot tell the pool's failure from the target's.
type TransportShaper interface {
	ShapeClient(base *http.Client, proxy *url.URL) (*http.Client, error)
}

// ProxyTunnelError reports that a proxy failed before the target was reached: a
// refused CONNECT, or an answer that could not be read. A shaper opens its own
// tunnel, so it is the one that must report this; the walk fails over to another
// candidate on it, because the request never left the proxy. A zero Status means
// the proxy never stated one.
type ProxyTunnelError struct {
	Status int
	Err    error
}

// Error names the refusal rather than the target, so the message cannot be
// mistaken for the upstream's answer.
func (e *ProxyTunnelError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("the proxy refused the CONNECT with status %d", e.Status)
	}
	return fmt.Sprintf("the proxy tunnel failed: %v", e.Err)
}

// Unwrap exposes the underlying failure, so a timeout still classifies as one.
func (e *ProxyTunnelError) Unwrap() error { return e.Err }

// StreamEnvelope is the optional seam a connector implements when its provider
// answers a stream inside an envelope: the HTTP status says the call was accepted
// while the first frame says whether it actually succeeded. A connector that needs
// none is unchanged, exactly as with Transformer, the core type-asserts for it and
// otherwise pipes the body through as it always has.
//
// An implementation must be safe for concurrent use and must not keep per-request
// state on itself: the state belongs to the reader it returns.
type StreamEnvelope interface {
	// OpenStream consumes the envelope's first frame and reports what it said. A
	// non-nil failure means the call did not succeed and the body is closed; the
	// caller treats it as an upstream failure rather than piping it. Otherwise the
	// returned body yields the provider's answer as ordinary SSE, replaying every
	// byte the peek took.
	OpenStream(body io.ReadCloser) (io.ReadCloser, *StreamFailure)
}

// StreamFailure is a provider's own answer that a streamed call did not succeed,
// carried out of a body the HTTP status does not describe. Status is what the
// provider reported, Quota says the account is spent rather than transiently
// failing, and Message is the reason in the provider's words, English, and safe to
// hand to the client's error envelope (AGENTS.md §1.3).
type StreamFailure struct {
	Status  int
	Message string
	Quota   bool
}

// RetryDecision is a connector's answer about retrying one target.
type RetryDecision struct {
	Retry bool

	// After is the wait before the next attempt. A zero value means retry
	// immediately, which is only appropriate when the connector knows the
	// failure was instantaneous.
	After time.Duration
}
