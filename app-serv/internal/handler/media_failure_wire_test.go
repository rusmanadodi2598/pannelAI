// Package handler adapts HTTP requests to service calls.
//
// @file      internal/handler/media_failure_wire_test.go
// @for       What a caller sees on the wire when a media provider refuses for a reason the status code lies about.
// @uses      net/http, strings, testing.
// @reason    The classification of these two refusals is asserted one layer down, but the promise a client can act on is a wire one: a throttled account answers 429 with a Retry-After and the vendor's own reason, and a spent account is never reported as a bad key. That is the half the live check would otherwise be the first to measure.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     handler
// @stability stable
// @since     2026-10-25
package handler

import (
	"net/http"
	"strings"
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
)

// TestMediaHandler_VendorRefusalsReachTheCallerAsThemselves pins the two wire
// shapes the §7.10 classification exists to produce.
func TestMediaHandler_VendorRefusalsReachTheCallerAsThemselves(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		body        string
		wantStatus  int
		wantCode    string
		wantMessage string
		wantRetry   bool
	}{
		{
			name: "a full video queue is a throttle with a wait", status: 503,
			body:       `{"error":{"code":"video_queue_full","message":"video queue is full, please retry later"}}`,
			wantStatus: http.StatusTooManyRequests, wantCode: `"RATE_LIMITED"`,
			wantMessage: "video queue is full, please retry later", wantRetry: true,
		},
		{
			name: "a spent account is not a bad key", status: 403,
			body:       `{"error":{"code":"insufficient_user_quota","message":"insufficient user quota"}}`,
			wantStatus: http.StatusServiceUnavailable, wantCode: `"BILLING_EXHAUSTED"`,
			wantMessage: "insufficient user quota",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, caller := newMediaHandlerFixture(t)
			caller.answer = dataplane.MediaResponse{Status: tc.status, Body: []byte(tc.body)}

			rr := do(t, http.MethodPost, "/api/v1/images/generations",
				`{"model":"agnes/agnes-image-2.5-flash","prompt":"a cat"}`, f.Images)
			if rr.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rr.Code, tc.wantStatus, rr.Body.String())
			}
			body := rr.Body.String()
			if !strings.Contains(body, tc.wantCode) {
				t.Fatalf("body = %s, want the %s code", body, tc.wantCode)
			}
			if !strings.Contains(body, tc.wantMessage) {
				t.Fatalf("body = %s, want the vendor's own reason kept", body)
			}
			if retry := rr.Header().Get("Retry-After"); tc.wantRetry != (retry != "") {
				t.Fatalf("Retry-After = %q, want it present %v (body: %s)", retry, tc.wantRetry, body)
			}
		})
	}
}
