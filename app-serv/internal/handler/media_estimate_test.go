// Package handler adapts HTTP requests to service calls.
//
// @file      internal/handler/media_estimate_test.go
// @for       The §7.10 estimate route, end to end.
// @uses      net/http, strings, testing, internal/dataplane.
// @reason    The route exists so a client can price a generation it has not spent on, which makes two things worth pinning: the vendor's quoted number arrives as a number even when the vendor sends it as a string, and a provider with no quote route is refused by name rather than answered with a price nobody quoted.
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

// TestMediaHandler_Estimates pins the happy path: the caller's payload is priced
// at the provider's own quote route and the answer is normalized.
func TestMediaHandler_Estimates(t *testing.T) {
	f, caller := newMediaHandlerFixture(t)
	caller.answer = dataplane.MediaResponse{Status: 200, Body: []byte(`{"credits":"1.500","usd":0.03}`)}

	rr := do(t, http.MethodPost, "/api/v1/media/estimates",
		`{"kind":"image","model":"higgsfield/marketing-studio/image","prompt":"a cat","aspect_ratio":"16:9"}`,
		f.Estimates)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rr.Code, rr.Body.String())
	}
	body := decodeBody(t, rr)
	if body["credits"] != 1.5 || body["usd"] != 0.03 {
		t.Fatalf("body = %v, want the quoted credits and usd as numbers", body)
	}
	if body["provider"] != "higgsfield" || body["model"] != "marketing-studio/image" || body["unit"] != "image" {
		t.Fatalf("body = %v, want the answering provider, its model, and the unit", body)
	}
	if len(caller.requests) != 1 {
		t.Fatalf("upstream calls = %d, want one quote", len(caller.requests))
	}
	request := caller.requests[0]
	if request.URL != "https://api.higgsfield.ai/estimate/marketing-studio/image" {
		t.Fatalf("quote url = %q, want the estimate route under the block's base URL", request.URL)
	}
	if !strings.Contains(string(request.Body), `"model":"marketing-studio/image"`) {
		t.Fatalf("quote body = %s, want the model rewritten and the priced parameters kept", request.Body)
	}
	if !strings.Contains(string(request.Body), `"aspect_ratio":"16:9"`) {
		t.Fatalf("quote body = %s, want the caller's aspect ratio kept", request.Body)
	}
	if strings.Contains(string(request.Body), `"kind"`) {
		t.Fatalf("quote body = %s, want the route's own kind word kept out of the provider's payload", request.Body)
	}
}

// TestMediaHandler_EstimatesRefusesAProviderWithoutAQuoteRoute pins the honest
// gap: a provider that declares no estimate route is refused by name instead of
// answered with a price nobody quoted.
func TestMediaHandler_EstimatesRefusesAProviderWithoutAQuoteRoute(t *testing.T) {
	f, caller := newMediaHandlerFixture(t)

	rr := do(t, http.MethodPost, "/api/v1/media/estimates",
		`{"kind":"video","model":"xai/grok-imagine-video","prompt":"a paper boat"}`, f.Estimates)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body: %s)", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"PROVIDER_NOT_ROUTABLE"`) {
		t.Fatalf("body = %s, want the not-routable refusal", rr.Body.String())
	}
	if len(caller.requests) != 0 {
		t.Fatalf("upstream calls = %d, want none before the refusal", len(caller.requests))
	}
}
