// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_upload_hosts_test.go
// @for       The host rule that bounds a presigned upload write.
// @uses      internal/registry, strings, testing.
// @reason    The slot address arrives in an upstream response body, so this rule is what stands between a provider answer and a write to a link-local metadata service or somebody else's domain. Host checks fail on the lookalike cases, and the one route-level test covers the metadata address only, so every boundary the rule claims is pinned here instead.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"strings"
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/registry"
)

func TestRefuseForeignUpload(t *testing.T) {
	call := MediaCall{
		BaseURL: "https://api.higgsfield.ai",
		Media:   registry.MediaConfig{UploadHosts: []string{"higgsfield.ai"}},
	}
	tests := []struct {
		name       string
		slot       string
		wantRefuse bool
	}{
		{name: "the block's own host", slot: "https://api.higgsfield.ai/s/abc"},
		{name: "a subdomain of a declared host", slot: "https://cdn.higgsfield.ai/s/abc"},
		{name: "a deep subdomain of a declared host", slot: "https://a.b.storage.higgsfield.ai/s/abc"},
		{
			name: "a host that only ends like a declared one",
			slot: "https://notthiggsfield.ai/s/abc", wantRefuse: true,
		},
		{
			name: "a declared host used as a prefix",
			slot: "https://higgsfield.ai.attacker.example/s/abc", wantRefuse: true,
		},
		{
			name: "a storage host nobody declared",
			slot: "https://storage.googleapis.com/bucket/obj", wantRefuse: true,
		},
		{
			name: "the link-local metadata service",
			slot: "http://169.254.169.254/latest/meta-data", wantRefuse: true,
		},
		{name: "an empty slot", slot: "", wantRefuse: true},
		{name: "a slot that is not a URL", slot: "not a url at all", wantRefuse: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := refuseForeignUpload(call, tc.slot)
			if tc.wantRefuse && err == nil {
				t.Fatalf("refuseForeignUpload(%q) accepted the slot, want it refused", tc.slot)
			}
			if !tc.wantRefuse && err != nil {
				t.Fatalf("refuseForeignUpload(%q) error = %v, want the write allowed", tc.slot, err)
			}
			if err != nil && !strings.Contains(err.Error(), "the upload slot") {
				t.Fatalf("error = %v, want a refusal that names the slot it rejected", err)
			}
		})
	}
}

// TestUploadHosts pins where the allowed set comes from: the block's own host plus
// what it declares, with the noise an operator can type left out.
func TestUploadHosts(t *testing.T) {
	call := MediaCall{
		BaseURL: "https://api.higgsfield.ai/v1",
		Media:   registry.MediaConfig{UploadHosts: []string{" Higgsfield.AI ", "", "cdn.example.com"}},
	}
	got := strings.Join(uploadHosts(call), ",")
	if got != "api.higgsfield.ai,higgsfield.ai,cdn.example.com" {
		t.Fatalf("uploadHosts() = %q, want the block host first and each declaration lowercased", got)
	}
}
