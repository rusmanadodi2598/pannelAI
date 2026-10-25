// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_image_plan_test.go
// @for       The rule that an image format is only routable when something can actually build it.
// @uses      internal/domain, internal/registry, strings, testing.
// @reason    Two halves of one promise live apart: the registry declares each provider's `format`, and this package decides whether the route accepts it. A format the route accepts with no builder behind it sends a body the provider would reject, and a format the route refuses is the honest answer only while nobody has written the builder, so both directions need a tripwire that reads the shipped registry rather than a list of ids someone maintains by hand.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"strings"
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/registry"
)

// TestImagePlans_RoutableOnlyWhenBuildable walks every provider that declares an
// image block and checks the format gate against the table that serves it.
func TestImagePlans_RoutableOnlyWhenBuildable(t *testing.T) {
	checked := 0
	for _, entry := range embeddedProviderIndex(t).All() {
		block, ok := entry.Media.For(registry.MediaImage)
		if !ok {
			continue
		}
		checked++
		canonical := block.Format == "" || strings.EqualFold(block.Format, "openai")
		buildable := canonical || imagePlans[entry.ID].create != nil
		routable := mediaFormatSupported(domain.MediaKindImage, block.Format)
		if routable && !buildable {
			t.Errorf("provider %q declares format %q that the route accepts, but no image builder speaks it",
				entry.ID, block.Format)
		}
		if !routable && buildable {
			t.Errorf("provider %q declares format %q that this package can build, but the route refuses it",
				entry.ID, block.Format)
		}
	}
	if checked == 0 {
		t.Fatal("no provider declares an image block, so the walk proved nothing")
	}
}
