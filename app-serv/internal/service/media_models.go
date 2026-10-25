// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_models.go
// @for       The §7.10 media model catalog, read from the embedded registry.
// @uses      internal/domain, internal/schema, internal/registry, strings.
// @reason    The data-plane model list is the chat catalog, so a client that discovers models there and then asks one of them for a picture is refused, and the alternative is a model table copied into every client. The registry already names each media model and the knobs it declares; this walks it and answers the same question in one round trip.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"context"
	"strings"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/registry"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// MediaModels lists the models the gateway can serve for one media kind. A
// provider is only asked when its block for that kind exists: naming an image
// model on a provider with no image block would advertise a call that the route
// refuses by name.
//
// A provider passing model ids through (`passthrough_models`, because the vendor
// publishes no feed) contributes no row. The caller is expected to allow a typed
// id, which is what the reference's own clients do.
func (s *MediaCallService) MediaModels(_ context.Context, kind string) (schema.MediaModelList, error) {
	mediaKind := domain.MediaKind(strings.ToLower(strings.TrimSpace(kind)))
	list := schema.MediaModelList{Object: "list", Data: []schema.MediaModel{}}
	for _, entry := range s.index.All() {
		if _, declared := entry.Media.For(registry.MediaKind(mediaKind)); !declared {
			continue
		}
		for _, model := range entry.Models {
			if !strings.EqualFold(strings.TrimSpace(model.Kind), string(mediaKind)) {
				continue
			}
			list.Data = append(list.Data, schema.MediaModel{
				ID:      entry.ID + "/" + model.ID,
				Object:  "model",
				OwnedBy: entry.ID,
				Kind:    string(mediaKind),
				Params:  model.Params,
			})
		}
	}
	return list, nil
}
