// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_size.go
// @for       The frame-shape vocabulary the image routes share between a pixel size and a named ratio.
// @uses      math, strconv, strings.
// @reason    The OpenAI image contract names a size as `WxH`, while the providers that draw pictures name a tier and a shape (`2K` plus `3:2`). A client that had to learn both spellings per provider is the thing this gateway exists to avoid, so the translation is one rule in one place: read what the caller wrote, name the closest shape, and let the provider's own table pick the tier.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"math"
	"strconv"
	"strings"
)

// imageRatio is one frame shape an image provider accepts as `ratio`.
type imageRatio struct {
	Name string
	W, H float64
}

// imageRatios is the shape set the image dialects know. It is the union the
// providers name: a square, the two video shapes, the two photo shapes, the
// portrait and landscape document shapes, and the ultrawide strip.
var imageRatios = []imageRatio{
	{Name: "1:1", W: 1, H: 1},
	{Name: "4:3", W: 4, H: 3},
	{Name: "3:4", W: 3, H: 4},
	{Name: "16:9", W: 16, H: 9},
	{Name: "9:16", W: 9, H: 16},
	{Name: "3:2", W: 3, H: 2},
	{Name: "2:3", W: 2, H: 3},
	{Name: "21:9", W: 21, H: 9},
}

// parseImageSize reads the `WxH` form the OpenAI image contract uses. A size
// that is already a tier name (`2K`) or anything else is reported as unparsed so
// the caller leaves it untouched rather than guessing a shape from it.
func parseImageSize(size string) (width, height int, ok bool) {
	wText, hText, found := strings.Cut(strings.ToLower(strings.TrimSpace(size)), "x")
	if !found {
		return 0, 0, false
	}
	width, err := strconv.Atoi(strings.TrimSpace(wText))
	if err != nil || width <= 0 {
		return 0, 0, false
	}
	height, err = strconv.Atoi(strings.TrimSpace(hText))
	if err != nil || height <= 0 {
		return 0, 0, false
	}
	return width, height, true
}

// nearestImageRatio names the shape a pixel pair asks for. The distance is on the
// log of the aspect, so 1536x1024 and 2496x1664 are the same shape and a
// portrait pair never lands on its landscape twin.
func nearestImageRatio(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	want := math.Log(float64(width) / float64(height))
	best, bestDistance := "", math.MaxFloat64
	for _, ratio := range imageRatios {
		distance := math.Abs(want - math.Log(ratio.W/ratio.H))
		if distance < bestDistance {
			best, bestDistance = ratio.Name, distance
		}
	}
	return best
}

// imageRatioOf answers the shape a request means: the caller's own `ratio` when
// it named one, the shape its pixel size describes otherwise.
func imageRatioOf(size, ratio string) string {
	if trimmed := strings.TrimSpace(ratio); trimmed != "" {
		return trimmed
	}
	width, height, ok := parseImageSize(size)
	if !ok {
		return ""
	}
	return nearestImageRatio(width, height)
}
