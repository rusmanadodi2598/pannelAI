// Package provider implements the per-provider connectors the gateway calls.
//
// @file      internal/provider/failure_signature.go
// @for       The signature registry: how one upstream refusal is recognised, which class it belongs to, and when the vendor says the key may serve again.
// @uses      internal/domain, regexp, strings, sync.
// @reason    A 429 is two different failures depending on the vendor: "under heavy load" lifts in minutes, "you've used this period's free allowance" does not lift until the date the same body prints. Only the connector layer knows which vendors say which, so the mechanism lives here and the vendor wordings it reads live in the table beside it (failure_signature_seed.go), and the core asks one question.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-15
package provider

import (
	"regexp"
	"strings"
	"sync"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
)

// Signature is one recognisable upstream refusal.
type Signature struct {
	// ID names the signature in the log and in upstream_keys.signature_id.
	ID string
	// Provider scopes the signature to one registry id. Empty matches any.
	Provider string
	// Host scopes the signature to one upstream hostname, or to its subdomains.
	// Empty matches any.
	Host string
	// Status scopes the signature to one HTTP status. Zero matches any.
	Status int
	// Pattern matches the refusal body. It is the common case: a vendor's
	// throttle and its spent allowance arrive under the same status and are told
	// apart only by their wording.
	Pattern *regexp.Regexp
	// Match is the escape hatch for a refusal the connector already decoded,
	// where a regexp over the body would only re-guess what it knows.
	Match func(Failure) bool
	// Class is what the refusal is.
	Class domain.FailureClass
	// Reset reads the vendor's own reset out of the body.
	Reset *ResetParser
	// Retryable overrides the class's answer, when set.
	Retryable *bool
	// Policy overrides the class's action, ceiling and cooldown, when set.
	Policy domain.FailureClassPolicy
}

// matches reports whether this signature recognises the failure. Every scope the
// signature names must agree: an unscoped one matches on its pattern alone.
func (s Signature) matches(f Failure) bool {
	if s.Provider != "" && s.Provider != f.Provider {
		return false
	}
	if s.Host != "" && !hostMatches(f.Host, s.Host) {
		return false
	}
	if s.Status != 0 && s.Status != f.Status {
		return false
	}
	if s.Match != nil {
		return s.Match(f)
	}
	if s.Pattern == nil {
		return false
	}
	return s.Pattern.Match(f.Body)
}

// hostMatches reports whether an upstream host is the scoping host or one of its
// subdomains, so one entry covers api.tokenharbor.ai as well as tokenharbor.ai.
func hostMatches(host, scope string) bool {
	host = strings.ToLower(host)
	scope = strings.ToLower(scope)
	return host == scope || strings.HasSuffix(host, "."+scope)
}

var (
	signatureMu sync.RWMutex
	signatures  = append([]Signature{}, seedSignatures...)
)

// RegisterSignature adds a signature at boot. It is how a vendor nobody seeded
// is taught without touching the core: the last registered signature wins, so a
// later entry can override a seeded one for the same refusal.
func RegisterSignature(signature Signature) {
	signatureMu.Lock()
	defer signatureMu.Unlock()
	signatures = append([]Signature{signature}, signatures...)
}

// ResetSignatures restores the seeded registry, for a test that registered its own.
func ResetSignatures() {
	signatureMu.Lock()
	defer signatureMu.Unlock()
	signatures = append([]Signature{}, seedSignatures...)
}

// Classify recognises one upstream refusal. A failure no signature claims still
// answers what its status alone can carry, which is the behaviour this replaced:
// the registry can only ever be more specific than the status, never less.
func Classify(f Failure) FailureVerdict {
	signatureMu.RLock()
	table := signatures
	signatureMu.RUnlock()

	for _, signature := range table {
		if !signature.matches(f) {
			continue
		}
		verdict := FailureVerdict{
			Class:       signature.Class,
			SignatureID: signature.ID,
			retryable:   signature.Retryable,
			Policy:      signature.Policy,
		}
		// The source is named only where a statement was actually found: a
		// signature that recognised the failure but read no date and no header
		// from it leaves the source empty, which stores as `default` and tells an
		// operator the wait was the gateway's own reckoning.
		if when, ok := signature.Reset.Parse(f.Body); ok {
			verdict.ResetAt, verdict.ResetSource = when, domain.ResetSourceBody
		} else if when := firstReset(genericResets, f.Body); !when.IsZero() {
			verdict.ResetAt, verdict.ResetSource = when, domain.ResetSourceBody
		} else {
			verdict.applyRetryAfter(f)
		}
		return verdict
	}

	verdict := FailureVerdict{Class: domain.FailureClassForStatus(f.Status)}
	if when := firstReset(genericResets, f.Body); !when.IsZero() {
		verdict.ResetAt, verdict.ResetSource = when, domain.ResetSourceBody
	} else {
		verdict.applyRetryAfter(f)
	}
	return verdict
}

// applyRetryAfter falls back to the header the vendor sent. It reports the wait
// rather than an instant, because a Retry-After is a duration the vendor guessed
// for its own queue and the park still holds it to the class ceiling.
func (v *FailureVerdict) applyRetryAfter(f Failure) {
	wait := RetryAfter(f.Header)
	if wait <= 0 {
		return
	}
	v.RetryAfter = wait
	v.ResetSource = domain.ResetSourceHeader
}
