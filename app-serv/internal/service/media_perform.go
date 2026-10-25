// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_perform.go
// @for       Running one prepared §7.10 call: the outbound request, the answer read, the endpoint's health, and the accounting row.
// @uses      internal/dataplane, internal/domain, context, strings, time.
// @reason    A provider can report a failure inside a 200, MiniMax answers a `base_resp.status_code` envelope and Gemini can answer no audio at all, so reading the answer is part of classifying it. Keeping the read here means such a call is recorded the way the client experienced it, rather than as a served call (the G17 rule applied to the media plane), and it is separate from media_call.go so both files stay inside the AGENTS.md §1.1 line budget.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-09-19
package service

import (
	"context"
	"strings"
	"time"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
)

// mediaAnswerReader maps one upstream answer into the bytes a route returns. A
// nil reader passes the answer through, which is what the kinds whose answer is
// already the route's own shape use.
type mediaAnswerReader func(status int, body []byte) ([]byte, error)

// Perform runs one prepared call, reads its answer, records its accounting, and
// applies its answer to the endpoint's health, so a media route feeds the same
// circuit state the chat plane reads. The key id is the authenticated caller's,
// recorded on both rows the call writes (SPEC-API-001 §7.12/§7.13).
//
// A request may carry a URL of its own: a provider whose endpoint names the
// model or the voice in its path builds it from the prepared target.
func (s *MediaCallService) Perform(ctx context.Context, call MediaCall, request dataplane.MediaRequest, keyID string, read mediaAnswerReader) (dataplane.MediaResponse, error) {
	if strings.TrimSpace(request.URL) == "" {
		request.URL = call.Target
	}
	// The provider's own proxy binding decides this call's route (docs/PORT/
	// 009-PORT-PROVIDER-PROXY.md D7): stamping it here is what lets every media
	// kind inherit the rule without each builder knowing about it.
	request.ProviderID = call.ProviderID
	request.Headers = mergeHeaders(call.Headers, request.Headers)
	if request.TimeoutMS == 0 {
		request.TimeoutMS = call.Media.TimeoutMS
	}

	started := time.Now()
	// The marker opens once the provider and its endpoint are known and closes
	// before this call returns, whichever way it ends, so the drawing lights a
	// node for exactly as long as the provider is being called (SPEC-UI-001
	// §6.5). A nil seam returns a release that does nothing.
	release := markActiveRequest(ctx, s.active, call.ProviderID, call.Selection.Endpoint.ID(), call.accountingModel())
	defer release()

	answer, err := s.caller.Do(ctx, request)
	latencyMS := time.Since(started).Milliseconds()

	// One exit from the classification, so a call is recorded exactly once
	// whichever way it ended: unreachable, rejected, or served.
	failure := err
	switch {
	case err != nil:
		call.recordFailure(ctx, s.router, "the media upstream could not be reached",
			domain.KeyFailureTarget, domain.RestDirective{
				Class:  domain.FailureTargetUnreachable,
				Source: domain.ResetSourceDefault,
			})
	case answer.Status < 200 || answer.Status >= 300:
		// The refusal is classified from the status, the vendor's headers, and its
		// body together, the same way a chat refusal is: a queue that empties in
		// seconds and an account with no credit are not the same event, and a
		// 5xx-shaped outage is not what either of them should report.
		message := upstreamMessageOf(answer.Body)
		refusal := dataplane.ClassifyMediaRefusal(call.ProviderID, request.URL,
			answer.Status, answer.Header, answer.Body, message)
		failure = refusal.Err
		call.recordFailure(ctx, s.router, message, refusal.Class, refusal.Rest)
	default:
		failure = s.served(ctx, call, read, &answer)
	}
	s.recorder.record(ctx, call.Outcome(), keyID, mediaCost(call.Media.CostPerQuery), latencyMS, failure)

	if failure == nil {
		return answer, nil
	}
	if err != nil {
		return dataplane.MediaResponse{}, err
	}
	return answer, failure
}

// recordFailure applies an upstream failure to the endpoint's circuit state,
// unless the call is one whose outcome must not touch it (a poll).
//
// The rest directive is what the classification learned from the vendor: the wait
// its Retry-After named, the reset its body stated, and the signature that
// recognised the refusal. Media answers carry their headers to the classifier
// now, so a throttle is parked for the wait the vendor named rather than for the
// class's ladder alone.
func (c MediaCall) recordFailure(ctx context.Context, router MediaRouter, reason string, class domain.KeyFailureClass, rest domain.RestDirective) {
	if c.SkipHealth {
		return
	}
	// reason: the upstream failure is the client's error; a failed health write
	// retries on the next call rather than replacing this one.
	_ = router.RecordFailure(ctx, c.Selection, reason, class, rest)
}

// served reads a 2xx answer and applies it to the endpoint's health. A reader
// that refuses the answer turns the 200 into the rejection the client received,
// so the usage row cannot call a failed call served.
func (s *MediaCallService) served(ctx context.Context, call MediaCall, read mediaAnswerReader, answer *dataplane.MediaResponse) error {
	if read != nil {
		body, err := read(answer.Status, answer.Body)
		if err != nil {
			call.recordFailure(ctx, s.router, "the media upstream rejected the request",
				domain.KeyFailureTarget, domain.RestDirective{})
			return err
		}
		answer.Body = body
	}
	if call.SkipHealth {
		return nil
	}
	return s.router.RecordSuccess(ctx, call.Selection)
}
