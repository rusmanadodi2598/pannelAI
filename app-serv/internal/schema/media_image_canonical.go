// Package schema holds request/response DTOs and their validation rules.
//
// @file      internal/schema/media_image_canonical.go
// @for       Building the upstream image payload from the client's own body instead of re-encoding a typed one.
// @uses      encoding/json, internal/domain, strings.
// @reason    A typed body drops what it does not name, and the image providers disagree on what they name: Agnes reads `ratio`, `image`, and `return_base64`, Higgsfield reads `aspect_ratio` and `resolution`, and a client that must re-send what the gateway already threw away is a client that has to be rebuilt for every new provider. So the canonical members of ImageRequest always travel, and a provider-specific member travels when the kind's block lists it in `body_fields` (SPEC-API-001 §7.10). The video route reached the same rule first (media_video.go:RewriteVideoModel).
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     schema
// @stability stable
// @since     2026-10-25
package schema

import (
	"encoding/json"
	"strings"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
)

// canonicalImageFields are the image members this contract owns. They always
// travel to the upstream, because a provider that does not read one simply
// ignores it, while dropping one would take a choice away from the caller.
var canonicalImageFields = map[string]bool{
	"model": true, "prompt": true, "n": true, "size": true, "ratio": true,
	"quality": true, "style": true, "response_format": true, "seed": true,
	"reference_images": true,
}

// ImageRequestBody builds the payload one image endpoint receives.
//
// The model member is rewritten to the id the upstream expects and every other
// canonical member is kept as the client wrote it. A member outside the contract
// is forwarded only when the kind's `body_fields` names it, so a provider's own
// knob stays reachable without the route becoming a raw proxy: an unlisted member
// is dropped rather than sent to an API that would read it as a wrong request.
func ImageRequestBody(raw []byte, upstreamModel string, bodyFields []string) ([]byte, error) {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return nil, domain.NewValidationError("invalid request body: " + jsonErrorTail(err))
	}
	if members == nil {
		return nil, domain.NewValidationError("invalid request body: the body must be a JSON object")
	}
	encodedModel, err := json.Marshal(upstreamModel)
	if err != nil {
		return nil, domain.NewInternalError("the model could not be written into the image request")
	}
	members["model"] = encodedModel

	payload := make(map[string]json.RawMessage, len(members))
	for name, value := range members {
		if canonicalImageFields[name] || allowsImageField(bodyFields, name) {
			payload[name] = value
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, domain.NewInternalError("the image request could not be built")
	}
	return encoded, nil
}

// allowsImageField reports whether a provider block names one member. The
// comparison trims, because `body_fields` is hand-authored YAML in the registry.
func allowsImageField(bodyFields []string, name string) bool {
	for _, field := range bodyFields {
		if strings.TrimSpace(field) == name {
			return true
		}
	}
	return false
}
