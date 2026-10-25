// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_estimate.go
// @for       The §7.10 cost-estimate use case: quoting one generation through the provider's own estimate route.
// @uses      context, encoding/json, internal/dataplane, internal/domain, internal/schema, strconv, strings.
// @reason    A client choosing between models has to know what each costs before it spends, and only the provider knows its own price for the account the gateway presents. Asking the provider is also the honest answer: a price table copied into this gateway would be wrong the first time the vendor repriced, and a client told the wrong price makes the wrong choice.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// EstimateMedia quotes one generation. The caller's own payload is what gets
// priced, with only its model rewritten, because a price depends on the
// parameters (a clip's duration, an image's resolution) rather than the model id
// alone.
func (s *MediaCallService) EstimateMedia(
	ctx context.Context, req schema.EstimateRequest, raw []byte, keyID string,
) (schema.MediaEstimate, dataplane.Outcome, error) {
	kind, err := mediaKindOf(req.Kind)
	if err != nil {
		return schema.MediaEstimate{}, dataplane.Outcome{}, err
	}
	call, err := s.prepareForCall(ctx, req.Model, kind, nil, keyID)
	if err != nil {
		return schema.MediaEstimate{}, dataplane.Outcome{}, err
	}
	prefix := strings.TrimSpace(call.Media.EstimatePrefix)
	if prefix == "" {
		return schema.MediaEstimate{}, call.Outcome(), dataplane.ProviderNotRoutable(
			"provider " + call.ProviderID + " declares no estimate route for " + string(kind))
	}
	// A quote is not a generation: the vendor refusing this model or these
	// parameters says nothing about the credential, so the estimate writes usage
	// but no endpoint health, the same rule the video poll follows.
	call.SkipHealth = true
	body, err := estimateBody(raw, call.UpstreamModel)
	if err != nil {
		return schema.MediaEstimate{}, call.Outcome(), err
	}
	target, err := dataplane.MediaPath(call.Target, prefix+"/"+call.UpstreamModel)
	if err != nil {
		return schema.MediaEstimate{}, call.Outcome(), err
	}
	answer, err := s.Perform(ctx, call, dataplane.MediaRequest{Method: "POST", URL: target, Body: body}, keyID, nil)
	if err != nil {
		return schema.MediaEstimate{}, call.Outcome(), err
	}
	quote, err := readEstimateAnswer(answer.Body)
	quote.Provider = call.ProviderID
	quote.Model = call.UpstreamModel
	quote.Unit = string(kind)
	return quote, call.Outcome(), err
}

// estimateBody prepares the caller's payload for its provider: `kind` is dropped
// and the model becomes the upstream's own id.
//
// `kind` names which of the provider's blocks prices the call, so it is this
// gateway's routing word rather than a member the vendor defines, and the rule §7.10
// states for generation is that a provider is not sent a field it does not read.
func estimateBody(raw []byte, upstreamModel string) ([]byte, error) {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return nil, dataplane.InternalError("the estimate request could not be read", err)
	}
	delete(members, "kind")
	encoded, err := json.Marshal(members)
	if err != nil {
		return nil, dataplane.InternalError("the estimate request could not be built", err)
	}
	return schema.RewriteVideoModel(encoded, upstreamModel)
}

// mediaKindOf maps the request's kind onto the media kind whose block answers.
func mediaKindOf(kind string) (domain.MediaKind, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case string(domain.MediaKindImage):
		return domain.MediaKindImage, nil
	case string(domain.MediaKindVideo):
		return domain.MediaKindVideo, nil
	default:
		return "", dataplane.ValidationError("the estimate kind must be image or video")
	}
}

// estimateAnswer is the price shape the media providers share: two numbers that
// some vendors send as JSON numbers and others send as quoted decimals.
type estimateAnswer struct {
	Credits json.RawMessage `json:"credits"`
	USD     json.RawMessage `json:"usd"`
}

// readEstimateAnswer reads the quote. An answer that carries neither number is
// reported as no price rather than a refusal: the model is generatable, the
// vendor just did not say what it costs.
func readEstimateAnswer(body []byte) (schema.MediaEstimate, error) {
	var answer estimateAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		return schema.MediaEstimate{}, dataplane.InternalError("the estimate answer could not be read", err)
	}
	return schema.MediaEstimate{Credits: estimateNumber(answer.Credits), USD: estimateNumber(answer.USD)}, nil
}

// estimateNumber reads one quoted or bare decimal, answering nil when the
// provider sent nothing usable. A zero is a real answer and stays a zero.
func estimateNumber(raw json.RawMessage) *float64 {
	text := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if text == "" || text == "null" {
		return nil
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil
	}
	return &value
}
