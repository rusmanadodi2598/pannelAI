// Package dataplane routes a client request through the gateway: it resolves the
// model string, picks an upstream endpoint and key, translates the wire format,
// and performs the outbound call.
//
// @file      internal/dataplane/media_failure.go
// @for       Reading one media refusal through the same signature registry the chat plane consults.
// @uses      internal/domain, net/http.
// @reason    A media call used to be classified from its status alone, so Agnes's 403 for a model its account cannot afford was recorded as a broken credential (parking a key that free models still serve with) and its 503 queue became a 502 outage. The chat plane already answers both from the body and the vendor's own headers; this is the same question asked of a media answer, so both planes report one refusal the same way.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package dataplane

import (
	"net/http"
	"time"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
)

// MediaRefusal is one media refusal, classified once where its status, headers,
// and body are all still in hand. The three answers travel together so the park,
// the client's error, and the recorded reason cannot disagree about one call.
type MediaRefusal struct {
	// Err is what the route answers with.
	Err error
	// Class is the parking class the key's health reads.
	Class domain.KeyFailureClass
	// Rest is the wait the vendor named, or the class's own ladder.
	Rest domain.RestDirective
	// SignatureID names the signature that recognised the refusal, empty when the
	// status alone decided it. It is recorded with the key so the panel can show
	// which vendor rule fired.
	SignatureID string
}

// ClassifyMediaRefusal reads one non-2xx media answer. A refusal no signature
// recognises keeps the answer its status alone carried before, so this can only
// sharpen a classification, never loosen one.
func ClassifyMediaRefusal(providerID, rawURL string, status int, header http.Header, body []byte, message string) MediaRefusal {
	failure := &UpstreamError{Status: status, Header: header, Body: body, Message: message}
	classifyFailure(failure, providerID, rawURL)
	rest := failureRest(failure)
	err := clientErrorFor(failure)
	// A throttle the vendor put no number on is still a wait this gateway
	// enforces: the credential is parked for the signature's cooldown, so the
	// caller is told that same number rather than left to guess when to return.
	// A wait the vendor did name is never overwritten.
	if named, ok := err.(*Error); ok && named.RetryAfter == 0 && rest.Policy.CooldownSeconds > 0 {
		named.RetryAfter = clampRetrySeconds(time.Duration(rest.Policy.CooldownSeconds) * time.Second)
	}
	return MediaRefusal{
		Err:         err,
		Class:       failureClass(failure),
		Rest:        rest,
		SignatureID: failure.SignatureID,
	}
}
