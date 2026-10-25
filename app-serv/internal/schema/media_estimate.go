// Package schema holds request/response DTOs and their validation rules.
//
// @file      internal/schema/media_estimate.go
// @for       The cost-estimate contract of SPEC-API-001 §7.10: what a caller asks about, and the price the provider quoted.
// @uses      encoding/json, internal/domain.
// @reason    A client choosing between models has to know what each one costs before it spends, and the only cheap authenticated call most media providers offer is their own estimate route. The gateway answers it in one shape so the client does not carry a price table per vendor, and so a provider change does not become a client change.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     schema
// @stability stable
// @since     2026-10-25
package schema

import (
	"encoding/json"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
)

// EstimateRequest is the body of POST /api/v1/media/estimates. `kind` names which
// of the provider's media blocks answers, because one provider draws and animates
// with different routes and neither can be inferred from a model path reliably.
type EstimateRequest struct {
	Kind  string `json:"kind" validate:"required,oneof=image video"`
	Model string `json:"model" validate:"required,min=1,max=200"`
}

// MediaEstimate is the price one generation carries. Credits is what the provider
// charges its own account in; USD is present only when the provider states it.
// A provider that quotes nothing answers with both fields absent rather than a
// guessed zero, because "free" and "unknown" are different answers to a client
// choosing a model.
type MediaEstimate struct {
	Provider string   `json:"provider"`
	Model    string   `json:"model"`
	Credits  *float64 `json:"credits,omitempty"`
	USD      *float64 `json:"usd,omitempty"`
	// Unit states what the price buys, e.g. one image or a clip of N seconds.
	Unit string `json:"unit,omitempty"`
}

// DecodeEstimateRequest decodes an estimate body into its typed contract.
func DecodeEstimateRequest(raw []byte) (EstimateRequest, error) {
	var req EstimateRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return EstimateRequest{}, domain.NewValidationError("invalid request body: " + jsonErrorTail(err))
	}
	return req, nil
}
