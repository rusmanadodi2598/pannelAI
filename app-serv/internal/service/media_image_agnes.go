// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_image_agnes.go
// @for       The Agnes AI image dialect: the tier-and-shape size, the base64 flag, and the reference-image member.
// @uses      internal/dataplane, internal/schema, encoding/json.
// @reason    Agnes reads `size` as a tier (`1K`..`4K`) beside a `ratio`, names its reference images `image`, and refuses `response_format` at the top level in favour of a `return_base64` flag. Its own documentation says an unsupported pixel size is normalized to the nearest tier, which would let a caller ask for 1536x1024 and receive a different picture than it asked for, so the size is resolved against the published table here rather than left to the vendor's rounding.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"encoding/json"
	"strconv"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
)

// agnesImageTierNames are the size tiers, in the order the table below lists
// their dimensions.
var agnesImageTierNames = [4]string{"1K", "2K", "3K", "4K"}

// agnesImageTiers is the dimension table Agnes publishes for its image models,
// per shape it accepts. It is the provider's own published geometry, not a
// rounding rule: the tiers are not simply double one another at every shape.
var agnesImageTiers = map[string][4][2]int{
	"1:1":  {{1024, 1024}, {2048, 2048}, {3072, 3072}, {4096, 4096}},
	"3:4":  {{864, 1152}, {1728, 2304}, {2592, 3456}, {3456, 4608}},
	"4:3":  {{1152, 864}, {2304, 1728}, {3456, 2592}, {4608, 3456}},
	"16:9": {{1312, 736}, {2624, 1472}, {3936, 2208}, {5248, 2944}},
	"9:16": {{736, 1312}, {1472, 2624}, {2208, 3936}, {2944, 5248}},
	"2:3":  {{832, 1248}, {1664, 2496}, {2496, 3744}, {3328, 4992}},
	"3:2":  {{1248, 832}, {2496, 1664}, {3744, 2496}, {4992, 3328}},
	"21:9": {{1568, 672}, {3136, 1344}, {4704, 2016}, {6272, 2688}},
}

// buildAgnesImageRequest speaks Agnes's image dialect. The canonical body is
// built first (model rewritten, declared extras kept) and then re-spelled, so a
// caller never has to know which provider the gateway walked to.
func buildAgnesImageRequest(call MediaCall, raw []byte) (dataplane.MediaRequest, error) {
	body, err := canonicalImageRequest(call, raw)
	if err != nil {
		return dataplane.MediaRequest{}, err
	}
	encoded, err := agnesImageBody(body.Body)
	if err != nil {
		return dataplane.MediaRequest{}, err
	}
	body.Body = encoded
	return body, nil
}

// agnesImageBody re-spells the canonical members the provider names differently.
// Members it does not recognize travel untouched, which is what keeps a newly
// declared `body_fields` entry working without a code change here.
func agnesImageBody(body []byte) ([]byte, error) {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(body, &members); err != nil {
		return nil, dataplane.InternalError("the image request could not be read", err)
	}
	// A top-level `response_format` is refused by this provider; base64 is a flag
	// and a URL is what an answer carries when no flag is set.
	if format, ok := members["response_format"]; ok {
		delete(members, "response_format")
		if jsonStringOf(format) == "b64_json" {
			members["return_base64"] = json.RawMessage("true")
		}
	}
	// `reference_images` is the contract's name for what Agnes calls `image`.
	if refs, ok := members["reference_images"]; ok {
		delete(members, "reference_images")
		members["image"] = refs
	}
	applyAgnesImageSize(members)
	encoded, err := json.Marshal(members)
	if err != nil {
		return nil, dataplane.InternalError("the image request could not be built", err)
	}
	return encoded, nil
}

// applyAgnesImageSize replaces a pixel size with the tier and shape the provider
// reads. A size that is already a tier, and a shape with no published table, are
// left exactly as the caller wrote them rather than guessed at.
func applyAgnesImageSize(members map[string]json.RawMessage) {
	size := jsonStringOf(members["size"])
	width, height, ok := parseImageSize(size)
	if !ok {
		return
	}
	ratio := imageRatioOf(size, jsonStringOf(members["ratio"]))
	tiers, known := agnesImageTiers[ratio]
	if !known {
		return
	}
	picked := len(tiers) - 1
	for index, dimensions := range tiers {
		if dimensions[0] >= width && dimensions[1] >= height {
			picked = index
			break
		}
	}
	members["size"] = jsonStringOfValue(agnesImageTierNames[picked])
	if _, stated := members["ratio"]; !stated {
		members["ratio"] = jsonStringOfValue(ratio)
	}
}

// jsonStringOf reads a JSON string member, answering empty when the member is
// absent or is not a string. A caller that sent a number where the contract names
// a string is refused by validation before it reaches a dialect.
func jsonStringOf(raw json.RawMessage) string {
	var value string
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

// jsonStringOfValue encodes one string as a JSON member value.
func jsonStringOfValue(value string) json.RawMessage {
	return json.RawMessage(strconv.Quote(value))
}
