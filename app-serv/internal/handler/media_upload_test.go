// Package handler adapts HTTP requests to service calls.
//
// @file      internal/handler/media_upload_test.go
// @for       The §7.10 reference-upload route, including the host rule that bounds the write.
// @uses      net/http, strings, testing, internal/dataplane.
// @reason    The route takes bytes from a client and hands them to an address that arrived in an upstream response body, which is the one destination shape the egress policy does not cover from the registry. These tests pin both halves: that a slot on the provider's own host is written with the vendor's headers, and that a slot anywhere else is refused before a byte leaves.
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

// uploadBody carries one small file: the base64 of "fake png bytes".
const uploadBody = `{"provider":"higgsfield","kind":"image","content_type":"image/png","data_base64":"ZmFrZSBwbmcgYnl0ZXM="}`

// TestMediaHandler_Uploads pins the two upstream calls: the slot exchange and the
// write, and the URL the route answers with.
func TestMediaHandler_Uploads(t *testing.T) {
	f, caller := newMediaHandlerFixture(t)
	caller.answers = []dataplane.MediaResponse{
		{Status: 200, Body: []byte(`{"public_url":"https://cdn.higgsfield.ai/a.png","upload_url":"https://api.higgsfield.ai/slot/abc","upload_headers":{"Content-Type":"image/png"}}`)},
		{Status: 200, Body: []byte(`ok`)},
	}

	rr := do(t, http.MethodPost, "/api/v1/media/uploads", uploadBody, f.Uploads)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rr.Code, rr.Body.String())
	}
	body := decodeBody(t, rr)
	if body["url"] != "https://cdn.higgsfield.ai/a.png" || body["provider"] != "higgsfield" || body["kind"] != "image" {
		t.Fatalf("body = %v, want the public URL and who served it", body)
	}
	if body["bytes"] != float64(len("fake png bytes")) {
		t.Fatalf("bytes = %v, want the decoded size", body["bytes"])
	}
	if len(caller.requests) != 2 {
		t.Fatalf("upstream calls = %d, want the slot exchange and the write", len(caller.requests))
	}
	slot, put := caller.requests[0], caller.requests[1]
	if slot.URL != "https://api.higgsfield.ai/files/generate-upload-url" {
		t.Fatalf("slot url = %q", slot.URL)
	}
	if put.Method != "PUT" || put.URL != "https://api.higgsfield.ai/slot/abc" {
		t.Fatalf("write = %s %s, want the slot's own address", put.Method, put.URL)
	}
	if put.Headers["Content-Type"] != "image/png" {
		t.Fatalf("write headers = %v, want the headers the provider asked for", put.Headers)
	}
	if string(put.Body) != "fake png bytes" {
		t.Fatalf("write body = %q, want the decoded file", put.Body)
	}
}

// TestMediaHandler_UploadsRefusesASlotOutsideTheProvidersHost is the egress rule:
// an upstream that answers a foreign address gets refused and nothing is written
// to it.
func TestMediaHandler_UploadsRefusesASlotOutsideTheProvidersHost(t *testing.T) {
	f, caller := newMediaHandlerFixture(t)
	caller.answers = []dataplane.MediaResponse{
		{Status: 200, Body: []byte(`{"public_url":"https://cdn.higgsfield.ai/a.png","upload_url":"http://169.254.169.254/latest/meta"}`)},
	}

	rr := do(t, http.MethodPost, "/api/v1/media/uploads", uploadBody, f.Uploads)
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "has not declared") {
		t.Fatalf("body = %s, want the host refusal to say why", rr.Body.String())
	}
	if len(caller.requests) != 1 {
		t.Fatalf("upstream calls = %d, want only the slot exchange", len(caller.requests))
	}
}

// TestMediaHandler_UploadsRefusesAProviderWithoutAnUploadRoute pins the honest
// gap: a provider that declares no upload route is refused by name.
func TestMediaHandler_UploadsRefusesAProviderWithoutAnUploadRoute(t *testing.T) {
	f, caller := newMediaHandlerFixture(t)

	rr := do(t, http.MethodPost, "/api/v1/media/uploads",
		`{"provider":"xai","kind":"video","content_type":"image/png","data_base64":"aGVsbG8td29ybGQ="}`, f.Uploads)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"PROVIDER_NOT_ROUTABLE"`) {
		t.Fatalf("status = %d body = %s, want the not-routable refusal", rr.Code, rr.Body.String())
	}
	if len(caller.requests) != 0 {
		t.Fatalf("upstream calls = %d, want none before the refusal", len(caller.requests))
	}
}
