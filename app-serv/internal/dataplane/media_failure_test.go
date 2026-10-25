// Package dataplane routes a client request through the gateway: it resolves the
// model string, picks an upstream endpoint and key, translates the wire format,
// and performs the outbound call.
//
// @file      internal/dataplane/media_failure_test.go
// @for       The classification a media refusal receives before it parks a key or reaches a client.
// @uses      errors, internal/domain, net/http, testing.
// @reason    Two Agnes refusals were the measured failure: a 403 that named a model the account cannot afford parked a working credential as an auth problem for an hour, and a 503 queue reached the client as a 502 outage. The classification is what tells those two apart from a real outage, so it is pinned here rather than trusted to a status code.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package dataplane

import (
	"errors"
	"net/http"
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
)

// TestClassifyMediaRefusal pins what each refusal is reported as, how the key is
// treated, and which signature decided it.
func TestClassifyMediaRefusal(t *testing.T) {
	tests := []struct {
		name          string
		provider      string
		url           string
		status        int
		header        http.Header
		body          string
		wantCode      string
		wantHTTP      int
		wantClass     domain.KeyFailureClass
		wantAction    domain.FailureAction
		wantSignature string
		wantRetry     int
	}{
		{
			name:     "a paid model on a spent account names the account, not the credential",
			provider: "agnes", url: "https://apihub.agnes-ai.com/v1/images/generations",
			status: http.StatusForbidden,
			body:   `{"error":{"code":"insufficient_user_quota","message":"insufficient user quota"}}`,
			// Billing, so the client sees an account condition; rotate, so the key
			// keeps serving the models that cost nothing.
			wantCode: CodeBillingExhausted, wantHTTP: http.StatusServiceUnavailable,
			wantClass: domain.KeyFailureBilling, wantAction: domain.FailureActionRotate,
			wantSignature: "agnes.model-quota",
		},
		{
			name:     "a full video queue is a throttle rather than an outage",
			provider: "agnes", url: "https://apihub.agnes-ai.com/v1/videos",
			status:   http.StatusServiceUnavailable,
			body:     `{"error":{"code":"video_queue_full","message":"video queue is full, please retry later"}}`,
			wantCode: CodeRateLimited, wantHTTP: http.StatusTooManyRequests,
			wantClass: domain.KeyFailureRateLimit, wantAction: domain.FailureActionPark,
			wantSignature: "agnes.video-queue-full",
			// The vendor named no wait, but the gateway parks the credential for
			// the signature's cooldown, so that is the number the caller is told.
			wantRetry: 15,
		},
		{
			name:     "a vendor Retry-After is handed to the client",
			provider: "openai", url: "https://api.openai.com/v1/images/generations",
			status: http.StatusTooManyRequests,
			header: http.Header{"Retry-After": []string{"30"}},
			body:   `{"error":{"message":"Too many requests"}}`,
			// No signature recognised it, so the status rule answers: a throttle.
			wantCode: CodeRateLimited, wantHTTP: http.StatusTooManyRequests,
			wantClass: domain.KeyFailureRateLimit, wantAction: domain.FailureActionPark,
			wantRetry: 30,
		},
		{
			name:     "an refused credential stays the credential's own problem",
			provider: "openai", url: "https://api.openai.com/v1/images/generations",
			status:   http.StatusUnauthorized,
			body:     `{"error":{"message":"Invalid API key"}}`,
			wantCode: CodeUpstreamError, wantHTTP: http.StatusBadGateway,
			wantClass: domain.KeyFailureAuth, wantAction: domain.FailureActionPark,
		},
		{
			name:     "a server outage is a transient park",
			provider: "xai", url: "https://api.x.ai/v1/images/generations",
			status:   http.StatusInternalServerError,
			body:     `upstream exploded`,
			wantCode: CodeUpstreamError, wantHTTP: http.StatusBadGateway,
			wantClass: domain.KeyFailureTransient, wantAction: domain.FailureActionPark,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			refusal := ClassifyMediaRefusal(tc.provider, tc.url, tc.status, tc.header, []byte(tc.body), "the upstream message")
			failure := AsError(refusal.Err)
			if failure.Code != tc.wantCode || failure.Status != tc.wantHTTP {
				t.Fatalf("client error = %s/%d, want %s/%d", failure.Code, failure.Status, tc.wantCode, tc.wantHTTP)
			}
			if failure.RetryAfter != tc.wantRetry {
				t.Fatalf("Retry-After = %d, want %d", failure.RetryAfter, tc.wantRetry)
			}
			if refusal.Class != tc.wantClass {
				t.Fatalf("parking class = %q, want %q", refusal.Class, tc.wantClass)
			}
			if got := refusal.Rest.ActionFor(refusal.Class); got != tc.wantAction {
				t.Fatalf("walk action = %q, want %q", got, tc.wantAction)
			}
			if refusal.SignatureID != tc.wantSignature {
				t.Fatalf("signature = %q, want %q", refusal.SignatureID, tc.wantSignature)
			}
		})
	}
}

// TestClassifyMediaRefusalKeepsTheVendorMessage pins that the refusal the client
// reads is the upstream's own words: the classification decides the code and the
// park, never the text. The wrapped cause stays off the wire (AGENTS.md §1.3).
func TestClassifyMediaRefusalKeepsTheVendorMessage(t *testing.T) {
	refusal := ClassifyMediaRefusal("agnes", "https://apihub.agnes-ai.com/v1/videos",
		http.StatusServiceUnavailable, nil, []byte(`{"error":{"code":"video_queue_full"}}`),
		"video queue is full, please retry later")
	failure := AsError(refusal.Err)
	if failure.Message != "video queue is full, please retry later" {
		t.Fatalf("message = %q, want the vendor's own wording", failure.Message)
	}
	// The refusal itself stays as the cause, which is what the usage row and the
	// log read; the client sees the message and the code only.
	var upstream *UpstreamError
	if !errors.As(refusal.Err, &upstream) || upstream.Status != http.StatusServiceUnavailable {
		t.Fatalf("cause = %v, want the upstream refusal behind it", refusal.Err)
	}
}
