// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_image_plan.go
// @for       The per-provider image dialects: how the caller's canonical body becomes the payload a provider reads.
// @uses      internal/dataplane, internal/schema, strings.
// @reason    The image providers disagree on the same request: OpenAI reads a pixel `size` and a top-level `response_format`, Agnes reads a tier plus a `ratio` and a `return_base64` flag, and a client that has to know each spelling is a client rebuilt for every provider. The table lives apart from the use case so media_image.go stays inside the AGENTS.md §1.1 budget, and it mirrors media_video_plan.go so one kind's dialects are read the same way.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"strings"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// imageRequestBuilder builds one provider's image payload from the caller's own
// body, which the canonical rule has already filtered and re-modeled.
type imageRequestBuilder func(call MediaCall, raw []byte) (dataplane.MediaRequest, error)

// imagePlan is one provider's image dialect.
type imagePlan struct {
	// create builds the request when the OpenAI shape cannot express the
	// dialect. Nil keeps the canonical body, which is what an OpenAI-compatible
	// endpoint reads directly.
	create imageRequestBuilder
	// jobAnswer says this provider's generation answers a job rather than the
	// asset itself, so the route waits for the asset before it answers the
	// caller. Higgsfield draws through the same status route its clips use.
	jobAnswer bool
}

// imagePlans is the per-provider table. A provider the table does not name speaks
// the OpenAI image shape, which is the contract's own default.
var imagePlans = map[string]imagePlan{
	"agnes":      {create: buildAgnesImageRequest},
	"higgsfield": {create: buildHiggsfieldImageCreation, jobAnswer: true},
}

// imagePlanFor answers one provider's dialect, defaulting to OpenAI.
func imagePlanFor(providerID string) imagePlan {
	if plan, ok := imagePlans[strings.ToLower(strings.TrimSpace(providerID))]; ok {
		return plan
	}
	return imagePlan{}
}

// creationRequest builds the request for one provider: the default forwards the
// caller's canonical body with the model rewritten, and a provider whose dialect
// needs more supplies its own builder.
func (p imagePlan) creationRequest(call MediaCall, raw []byte) (dataplane.MediaRequest, error) {
	if p.create != nil {
		return p.create(call, raw)
	}
	return canonicalImageRequest(call, raw)
}

// canonicalImageRequest is the OpenAI shape the contract describes: the model the
// upstream expects, the canonical members as the caller wrote them, and a
// provider-specific member only when the kind's block declares it.
func canonicalImageRequest(call MediaCall, raw []byte) (dataplane.MediaRequest, error) {
	body, err := schema.ImageRequestBody(raw, call.UpstreamModel, call.Media.BodyFields)
	if err != nil {
		return dataplane.MediaRequest{}, err
	}
	return dataplane.MediaRequest{Method: "POST", Body: body}, nil
}
