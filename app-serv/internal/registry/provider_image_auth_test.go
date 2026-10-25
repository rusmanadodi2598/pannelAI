// Package registry holds the embedded provider registry: the static provider
// catalog loaded once at boot.
//
// @file      internal/registry/provider_image_auth_test.go
// @for       The credential placement every image block must name, and the formats the gateway must refuse.
// @uses      testing, internal/registry.
// @reason    app-serv's media plane sends no credential at all when a block names none (dataplane/media_credential.go), and the reference's image blocks were ported without their auth fields, so seven of eight image providers could only answer 401. The generator writes the placement now; this pins that no block slipped through, and that the two blocks whose API is not OpenAI-shaped name a format so the route refuses them by name instead of dialing a payload they would reject.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     schema
// @stability stable
// @since     2026-10-25
package registry

import "testing"

// TestRegistry_EveryImageBlockNamesItsCredential walks the whole catalog rather
// than a list of ids, because the failure mode is a new provider added with the
// reference's nameless block.
func TestRegistry_EveryImageBlockNamesItsCredential(t *testing.T) {
	idx, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	declared := 0
	for _, entry := range idx.All() {
		image, ok := entry.Media.For(MediaImage)
		if !ok {
			continue
		}
		declared++
		if image.AuthType == "" || image.AuthHeader == "" {
			t.Errorf("provider %q declares an image block with auth %q/%q: the media plane would send it unauthenticated",
				entry.ID, image.AuthType, image.AuthHeader)
		}
		if image.BaseURL == "" {
			t.Errorf("provider %q declares an image block with no base_url", entry.ID)
		}
	}
	if declared == 0 {
		t.Fatal("no provider declares an image block, which means the walk saw nothing to check")
	}
}

// TestRegistry_NonOpenAIImageBlocksNameTheirFormat pins the two blocks whose API
// is not the OpenAI shape. A block declaring no format is treated as OpenAI and
// gets an OpenAI body, which is how a wrong-shaped call reads as an outage.
func TestRegistry_NonOpenAIImageBlocksNameTheirFormat(t *testing.T) {
	idx, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	tests := []struct {
		provider   string
		wantFormat string
		// wantHeader is the placement that provider's own kinds already use.
		wantHeader string
	}{
		{provider: "gemini", wantFormat: "gemini-image", wantHeader: "key"},
		{provider: "huggingface", wantFormat: "huggingface", wantHeader: "bearer"},
	}
	for _, tc := range tests {
		entry, ok := idx.Provider(tc.provider)
		if !ok {
			t.Fatalf("%s is missing from the registry", tc.provider)
		}
		image, ok := entry.Media.For(MediaImage)
		if !ok {
			t.Fatalf("%s declares no image block", tc.provider)
		}
		if image.Format != tc.wantFormat {
			t.Errorf("%s image format = %q, want %q so the route refuses it by name",
				tc.provider, image.Format, tc.wantFormat)
		}
		if image.AuthHeader != tc.wantHeader {
			t.Errorf("%s image auth_header = %q, want %q", tc.provider, image.AuthHeader, tc.wantHeader)
		}
	}
}
