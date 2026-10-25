// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_size_test.go
// @for       The pixel-size and ratio reading the image dialects depend on.
// @uses      testing.
// @reason    A tier-and-shape provider only helps a caller if `1536x1024` is read as the shape the caller meant: get the nearest-shape rule wrong and a portrait request draws a landscape picture, which is a silent wrong answer rather than a failure.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import "testing"

// TestParseImageSize pins what counts as a pixel size.
func TestParseImageSize(t *testing.T) {
	tests := []struct {
		size       string
		wantWidth  int
		wantHeight int
		wantOK     bool
	}{
		{size: "1536x1024", wantWidth: 1536, wantHeight: 1024, wantOK: true},
		{size: " 1024X1536 ", wantWidth: 1024, wantHeight: 1536, wantOK: true},
		{size: "2K"},
		{size: "1024"},
		{size: "0x100"},
		{size: "wide"},
		{size: ""},
	}
	for _, tc := range tests {
		width, height, ok := parseImageSize(tc.size)
		if ok != tc.wantOK || width != tc.wantWidth || height != tc.wantHeight {
			t.Errorf("parseImageSize(%q) = %d,%d,%v, want %d,%d,%v",
				tc.size, width, height, ok, tc.wantWidth, tc.wantHeight, tc.wantOK)
		}
	}
}

// TestNearestImageRatio pins the shape each pixel pair names, including the two
// pairs that share an aspect at different scales and the portrait twins that
// must not collapse onto their landscape forms.
func TestNearestImageRatio(t *testing.T) {
	tests := []struct {
		width, height int
		want          string
	}{
		{width: 1536, height: 1024, want: "3:2"},
		{width: 2496, height: 1664, want: "3:2"},
		{width: 1024, height: 1536, want: "2:3"},
		{width: 1024, height: 1024, want: "1:1"},
		{width: 1920, height: 1080, want: "16:9"},
		{width: 1080, height: 1920, want: "9:16"},
		{width: 2560, height: 1080, want: "21:9"},
		{width: 1024, height: 768, want: "4:3"},
		{width: 768, height: 1024, want: "3:4"},
		{width: 0, height: 100},
	}
	for _, tc := range tests {
		if got := nearestImageRatio(tc.width, tc.height); got != tc.want {
			t.Errorf("nearestImageRatio(%d,%d) = %q, want %q", tc.width, tc.height, got, tc.want)
		}
	}
}

// TestImageRatioOf pins that a stated ratio wins over the derived one, which is
// how a caller asks for a shape at a size the table does not list.
func TestImageRatioOf(t *testing.T) {
	if got := imageRatioOf("1536x1024", "16:9"); got != "16:9" {
		t.Fatalf("imageRatioOf with a stated ratio = %q, want 16:9", got)
	}
	if got := imageRatioOf("1536x1024", ""); got != "3:2" {
		t.Fatalf("imageRatioOf from a pixel size = %q, want 3:2", got)
	}
	if got := imageRatioOf("2K", ""); got != "" {
		t.Fatalf("imageRatioOf from a tier = %q, want no shape claimed", got)
	}
}
