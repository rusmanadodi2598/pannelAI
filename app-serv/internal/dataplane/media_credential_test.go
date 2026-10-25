// Package dataplane routes a client request through the gateway: it resolves the
// model string, picks an upstream endpoint and key, translates the wire format,
// and performs the outbound call.
//
// @file      internal/dataplane/media_credential_test.go
// @for       Every credential placement a media block can declare.
// @uses      internal/registry, net/http, testing.
// @reason    SPEC-API-001 §8.1 makes the per-kind block the only source of a media call's credential, and the placements differ by more than a header name: one writes a query parameter, one replaces the scheme word, one splits a pair into two headers. A wrong placement is a 401 the operator reads as a broken key, so each branch is pinned with the exact header or URL it must produce.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package dataplane

import (
	"strings"
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/registry"
)

// TestApplyMediaCredential pins each declared placement, including the empty
// secret: a provider that needs none must send no header rather than an empty
// bearer (G16).
func TestApplyMediaCredential(t *testing.T) {
	tests := []struct {
		name       string
		media      registry.MediaConfig
		secret     string
		wantAuth   string
		wantQuery  string
		wantAbsent []string
		// wantHeader names one more header the placement must write.
		wantHeader      string
		wantHeaderValue string
	}{
		{
			name: "bearer is the default scheme", media: registry.MediaConfig{AuthType: "apikey", AuthHeader: "bearer"},
			secret: "sk-1", wantAuth: "Bearer sk-1",
		},
		{
			name: "an auth type without a header keeps the documented default", media: registry.MediaConfig{AuthType: "apikey"},
			secret: "sk-1", wantAuth: "Bearer sk-1",
		},
		{
			name: "a declared prefix replaces the scheme word", media: registry.MediaConfig{
				AuthType: "apikey", AuthHeader: "bearer", AuthPrefix: "Key",
			},
			secret: "id:secret", wantAuth: "Key id:secret",
		},
		{
			name: "token is its own scheme", media: registry.MediaConfig{AuthType: "apikey", AuthHeader: "token"},
			secret: "dg-1", wantAuth: "Token dg-1",
		},
		{
			name: "basic carries the pair as-is", media: registry.MediaConfig{AuthType: "apikey", AuthHeader: "basic"},
			secret: "user:pass", wantAuth: "Basic user:pass",
		},
		{
			name: "a named header is written verbatim", media: registry.MediaConfig{AuthType: "apikey", AuthHeader: "xi-api-key"},
			secret: "el-1", wantAuth: "", wantAbsent: []string{"Authorization"},
			wantHeader: "Xi-Api-Key", wantHeaderValue: "el-1",
		},
		{
			name: "a query key rewrites the URL instead of a header", media: registry.MediaConfig{AuthType: "apikey", AuthHeader: "key"},
			secret: "g-1", wantAuth: "", wantQuery: "key=g-1", wantAbsent: []string{"Authorization"},
		},
		{
			name: "no credential sends no header", media: registry.MediaConfig{AuthType: registry.AuthNone},
			secret: "", wantAuth: "", wantAbsent: []string{"Authorization"},
		},
		{
			name: "a bearer provider with an empty secret sends nothing", media: registry.MediaConfig{AuthType: "apikey", AuthHeader: "bearer"},
			secret: "", wantAuth: "", wantAbsent: []string{"Authorization"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			headers := map[string]string{"Content-Type": "application/json"}
			target, err := applyMediaCredential("https://api.example.com/v1/images", headers, tc.media, tc.secret)
			if err != nil {
				t.Fatalf("applyMediaCredential() error = %v", err)
			}
			if got := headers["Authorization"]; got != tc.wantAuth {
				t.Fatalf("Authorization = %q, want %q", got, tc.wantAuth)
			}
			for _, absent := range tc.wantAbsent {
				if _, ok := headers[absent]; ok {
					t.Fatalf("header %q was written, want it absent", absent)
				}
			}
			if tc.wantQuery != "" && !strings.Contains(target, tc.wantQuery) {
				t.Fatalf("target = %q, want the credential as %q", target, tc.wantQuery)
			}
			if tc.wantHeader != "" {
				if got := headers[tc.wantHeader]; got != tc.wantHeaderValue {
					t.Fatalf("header %q = %q, want %q", tc.wantHeader, got, tc.wantHeaderValue)
				}
			}
		})
	}
}
