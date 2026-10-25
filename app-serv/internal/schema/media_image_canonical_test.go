// Package schema holds request/response DTOs and their validation rules.
//
// @file      internal/schema/media_image_canonical_test.go
// @for       The rules that build an upstream image payload out of the client's own body.
// @uses      encoding/json, strings, testing.
// @reason    The forwarding rule is what keeps a provider usable without a client change, and it fails in both directions: dropping a declared knob breaks the generation, forwarding an undeclared one gets the request refused by the upstream. The table pins which side of that line each member lands on.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     schema
// @stability stable
// @since     2026-10-25
package schema

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestImageRequestBody pins the model rewrite, the canonical members, and the
// block's `body_fields` allowlist.
func TestImageRequestBody(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		bodyFields []string
		want       map[string]string
		// absent names members that must not reach the upstream.
		absent []string
		// wantErr is the text a refusal must carry.
		wantErr string
	}{
		{
			name:       "rewrites the model and keeps the canonical members",
			raw:        `{"model":"agnes/agnes-image-2.5-flash","prompt":"a cat","size":"1K","ratio":"16:9"}`,
			bodyFields: nil,
			want:       map[string]string{"model": "agnes-image-2.5-flash", "prompt": "a cat", "size": "1K", "ratio": "16:9"},
		},
		{
			name:       "forwards a member the block declares",
			raw:        `{"model":"agnes/agnes-image-2.5-flash","prompt":"a cat","return_base64":true,"image":["data:image/png;base64,AAA"]}`,
			bodyFields: []string{"return_base64", "image"},
			want:       map[string]string{"model": "agnes-image-2.5-flash", "return_base64": "true"},
		},
		{
			name:       "drops a member the block does not declare",
			raw:        `{"model":"openai/gpt-image-1","prompt":"a cat","mystery":"yes"}`,
			bodyFields: []string{"quality"},
			absent:     []string{"mystery"},
			want:       map[string]string{"model": "gpt-image-1"},
		},
		{
			name:    "refuses a body that is not an object",
			raw:     `[{"model":"openai/gpt-image-1"}]`,
			wantErr: "invalid request body",
		},
		{
			name:    "refuses a body that is not JSON",
			raw:     `not json`,
			wantErr: "invalid request body",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := ImageRequestBody([]byte(tc.raw), tc.want["model"], tc.bodyFields)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want a refusal carrying %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ImageRequestBody() error = %v", err)
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &body); err != nil {
				t.Fatalf("decoding the payload: %v", err)
			}
			for field := range tc.want {
				if field == "model" {
					continue
				}
				if _, ok := body[field]; !ok {
					t.Fatalf("payload = %s, want member %q to travel", encoded, field)
				}
			}
			for _, field := range tc.absent {
				if _, ok := body[field]; ok {
					t.Fatalf("payload = %s, want member %q dropped", encoded, field)
				}
			}
			var model string
			if err := json.Unmarshal(body["model"], &model); err != nil || model != tc.want["model"] {
				t.Fatalf("model = %q (err %v), want %q", model, err, tc.want["model"])
			}
		})
	}
}

// TestImageRequestBodyKeepsTheClientOwnSpelling pins that a member is forwarded
// as written: the gateway rewrites the model and nothing else, so the upstream
// reads the values the caller chose rather than a re-encoding of them.
func TestImageRequestBodyKeepsTheClientOwnSpelling(t *testing.T) {
	encoded, err := ImageRequestBody(
		[]byte(`{"model":"openai/gpt-image-1","prompt":"a cat","n":3,"seed":7}`), "gpt-image-1", nil)
	if err != nil {
		t.Fatalf("ImageRequestBody() error = %v", err)
	}
	body := string(encoded)
	for _, want := range []string{`"n":3`, `"seed":7`, `"prompt":"a cat"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("payload = %s, want %q kept as written", body, want)
		}
	}
}
