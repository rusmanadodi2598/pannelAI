// Package registry holds the embedded provider registry: the static provider
// catalog loaded once at boot.
//
// @file      internal/registry/provider_higgsfield_test.go
// @for       The Higgsfield entry, its media blocks, and the chat route it must not answer.
// @uses      testing, internal/registry.
// @reason    Higgsfield is an app-serv entry the reference carries no row for, so nothing else catches a hand edit between generator runs. Two of its declarations are load-bearing in ways a typo would not otherwise show: the `Key` scheme prefix (a bearer of the same text is refused as a broken key) and the `higgsfield` transport format, which is what keeps a chat request naming the provider from being dialed at an API that serves no chat.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     schema
// @stability stable
// @since     2026-10-25
package registry

import "testing"

// TestRegistry_HiggsfieldEntry pins the transport, the two media blocks, and the
// routes the upload and estimate use cases read from them.
func TestRegistry_HiggsfieldEntry(t *testing.T) {
	idx, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	entry, ok := idx.Provider("higgsfield")
	if !ok {
		t.Fatal("higgsfield is missing from the embedded registry")
	}
	if entry.Transport.Format != "higgsfield" {
		t.Fatalf("transport format = %q, want higgsfield", entry.Transport.Format)
	}
	if entry.IsChatRoutable() {
		t.Fatal("a chat request naming Higgsfield must be refused as needing a connector, not dialed")
	}
	if !entry.PassthroughModels {
		t.Fatal("passthrough_models must be set: the model paths are slash-carrying and the vendor publishes no feed")
	}

	for _, kind := range []MediaKind{MediaImage, MediaVideo} {
		block, ok := entry.Media.For(kind)
		if !ok {
			t.Fatalf("media block %q is missing", kind)
		}
		if block.BaseURL != "https://api.higgsfield.ai" {
			t.Errorf("%s base_url = %q", kind, block.BaseURL)
		}
		if block.AuthType != "apikey" || block.AuthHeader != "bearer" || block.AuthPrefix != "Key" {
			t.Errorf("%s auth = %q/%q prefix %q, want apikey/bearer with the Key scheme", kind, block.AuthType, block.AuthHeader, block.AuthPrefix)
		}
		if block.Format != "higgsfield" {
			t.Errorf("%s format = %q, want higgsfield", kind, block.Format)
		}
		if block.UploadURL != "/files/generate-upload-url" {
			t.Errorf("%s upload_url = %q, want the presigned-slot route", kind, block.UploadURL)
		}
		// The upload route writes only where these hosts allow it, so the list is
		// a security boundary and belongs in the pinned contract.
		if len(block.UploadHosts) != 1 || block.UploadHosts[0] != "higgsfield.ai" {
			t.Errorf("%s upload_hosts = %v, want the vendor's own domain", kind, block.UploadHosts)
		}
		if block.EstimatePrefix != "/estimate" {
			t.Errorf("%s estimate_prefix = %q", kind, block.EstimatePrefix)
		}
		if len(block.BodyFields) == 0 {
			t.Errorf("%s declares no body_fields, so no model parameter would reach the vendor", kind)
		}
	}
	video, _ := entry.Media.For(MediaVideo)
	if video.PollURL != "/requests" {
		t.Fatalf("video poll_url = %q, want /requests", video.PollURL)
	}
}
