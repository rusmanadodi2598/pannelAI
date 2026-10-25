// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_image_agnes_test.go
// @for       The Agnes image dialect, driven through the route so a caller's canonical body is what is asserted.
// @uses      internal/dataplane, internal/schema, context, fmt, testing.
// @reason    The dialect is where the contract and the provider meet, and each rule there fails quietly: a size left as pixels is normalized by the vendor to a picture the caller did not ask for, and a top-level `response_format` is refused outright. The cases are the provider's own documented spellings, including the caller who already writes them.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// TestMediaCallService_GenerateImageSpeaksTheAgnesDialect pins that a caller
// writing the canonical contract reaches Agnes in Agnes's own spelling, and that
// a caller already writing Agnes's spelling is not rewritten twice. The fixture's
// agnes image block declares `image`, `return_base64`, and `extra_body`.
func TestMediaCallService_GenerateImageSpeaksTheAgnesDialect(t *testing.T) {
	tests := []struct {
		name string
		// raw is the caller's own body.
		raw string
		// wantStrings and wantAbsent name members of the payload the upstream sees.
		wantStrings map[string]string
		wantAbsent  []string
		// wantImage is set when the payload must carry reference images.
		wantImage int
	}{
		{
			name:        "a pixel size becomes the tier and shape Agnes reads",
			raw:         `{"model":"agnes/agnes-image-2.5-flash","prompt":"a cat","size":"1536x1024"}`,
			wantStrings: map[string]string{"model": "agnes-image-2.5-flash", "size": "2K", "ratio": "3:2"},
		},
		{
			// motionStory sends a vertical frame as OpenAI's nearest pixel box
			// (1024x1536, which is 2:3) alongside the shape it actually wants.
			// The stated shape has to win, or the frame comes back cropped.
			name:        "a stated shape beats the shape the pixel box implies",
			raw:         `{"model":"agnes/agnes-image-2.5-flash","prompt":"a cat","n":1,"size":"1024x1536","ratio":"9:16","response_format":"b64_json"}`,
			wantStrings: map[string]string{"size": "2K", "ratio": "9:16", "return_base64": "true"},
			wantAbsent:  []string{"response_format"},
		},
		{
			name:        "a base64 answer is a flag, not a top-level format",
			raw:         `{"model":"agnes/agnes-image-2.5-flash","prompt":"a cat","size":"1024x1024","response_format":"b64_json"}`,
			wantStrings: map[string]string{"size": "1K", "ratio": "1:1", "return_base64": "true"},
			wantAbsent:  []string{"response_format"},
		},
		{
			name:        "a url answer sends no flag at all",
			raw:         `{"model":"agnes/agnes-image-2.5-flash","prompt":"a cat","size":"1024x1024","response_format":"url"}`,
			wantStrings: map[string]string{"size": "1K"},
			wantAbsent:  []string{"response_format", "return_base64"},
		},
		{
			name:        "reference images travel under the provider's own name",
			raw:         `{"model":"agnes/agnes-image-2.5-flash","prompt":"a cat","reference_images":["https://img.example.com/ref.png"]}`,
			wantStrings: map[string]string{"prompt": "a cat"},
			wantAbsent:  []string{"reference_images"},
			wantImage:   1,
		},
		{
			name:        "a tier and a stated shape are left exactly as written",
			raw:         `{"model":"agnes/agnes-image-2.5-flash","prompt":"a cat","size":"4K","ratio":"21:9"}`,
			wantStrings: map[string]string{"size": "4K", "ratio": "21:9"},
		},
		{
			name:        "a member the block declares is forwarded untouched",
			raw:         `{"model":"agnes/agnes-image-2.5-flash","prompt":"a cat","return_base64":true,"extra_body":{"response_format":"url"},"mystery":1}`,
			wantStrings: map[string]string{"return_base64": "true"},
			wantAbsent:  []string{"mystery"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, caller, _ := mediaCallFixture(t)
			caller.answer = dataplane.MediaResponse{Status: 200, Body: []byte(`{"created":1,"data":[]}`)}

			if _, _, err := svc.GenerateImage(context.Background(), schema.ImageRequest{
				Model: "agnes/agnes-image-2.5-flash", Prompt: "a cat",
			}, []byte(tc.raw), ""); err != nil {
				t.Fatalf("GenerateImage() error = %v", err)
			}
			body := decodeJSONMap(t, caller.requests[0].Body)
			for field, want := range tc.wantStrings {
				if got, ok := body[field]; !ok || fmt.Sprint(got) != want {
					t.Fatalf("payload %q = %v (present %v), want %q", field, got, ok, want)
				}
			}
			for _, field := range tc.wantAbsent {
				if _, ok := body[field]; ok {
					t.Fatalf("payload = %v, want member %q gone", body, field)
				}
			}
			if tc.wantImage > 0 {
				images, ok := body["image"].([]any)
				if !ok || len(images) != tc.wantImage {
					t.Fatalf("payload image = %v, want %d reference images", body["image"], tc.wantImage)
				}
			}
		})
	}
}
