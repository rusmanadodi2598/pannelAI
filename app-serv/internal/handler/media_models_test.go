// Package handler adapts HTTP requests to service calls.
//
// @file      internal/handler/media_models_test.go
// @for       The GET /api/v1/media-models route: its answer and its missing-kind refusal.
// @uses      net/http, strings, testing.
// @reason    The route is what a client reads instead of carrying a provider table, so the two things worth pinning at this layer are that the list reaches the caller in the shape it parses and that an absent or unknown kind is the caller's mistake, answered as one.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     handler
// @stability stable
// @since     2026-10-25
package handler

import (
	"net/http"
	"strings"
	"testing"
)

// TestMediaHandler_MediaModels pins the answer a client gets for one kind.
func TestMediaHandler_MediaModels(t *testing.T) {
	f, _ := newMediaHandlerFixture(t)
	rr := do(t, http.MethodGet, "/api/v1/media-models?kind=image", "", f.MediaModels)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{`"object":"list"`, `"id":"openai/gpt-image-1"`, `"owned_by":"openai"`, `"kind":"image"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("body = %s, want it to carry %s", body, want)
		}
	}
	if strings.Contains(body, "gpt-4o") {
		t.Fatalf("body = %s, want no chat model in an image catalog", body)
	}
}

// TestMediaHandler_MediaModelsRequiresAKind pins that the route does not guess:
// a call without `kind`, or with a kind the media plane does not serve, is a
// validation failure rather than a list of everything.
func TestMediaHandler_MediaModelsRequiresAKind(t *testing.T) {
	for _, target := range []string{"/api/v1/media-models", "/api/v1/media-models?kind=search"} {
		t.Run(target, func(t *testing.T) {
			f, _ := newMediaHandlerFixture(t)
			rr := do(t, http.MethodGet, target, "", f.MediaModels)
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body: %s)", rr.Code, rr.Body.String())
			}
			if !strings.Contains(rr.Body.String(), `"VALIDATION_ERROR"`) {
				t.Fatalf("body = %s, want the VALIDATION_ERROR code", rr.Body.String())
			}
		})
	}
}
