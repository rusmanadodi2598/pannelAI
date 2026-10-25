// Package handler adapts HTTP requests to service calls.
//
// @file      internal/handler/media_estimate.go
// @for       The §7.10 cost-estimate route.
// @uses      internal/schema, net/http.
// @reason    The route decodes, authenticates, and answers the provider's own quote. It reads the body twice on purpose: once for the typed contract that decides which block answers, and once as written, because the price depends on the parameters the caller intends to send.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     handler
// @stability stable
// @since     2026-10-25
package handler

import (
	"net/http"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// Estimates serves POST /api/v1/media/estimates: it quotes one generation
// through the provider's own estimate route.
func (h *MediaHandler) Estimates(w http.ResponseWriter, r *http.Request) {
	keyID, ok := h.authorize(w, r)
	if !ok {
		return
	}
	raw, err := schema.ReadBody(r)
	if err != nil {
		writeDataPlaneError(w, err)
		return
	}
	req, err := schema.DecodeEstimateRequest(raw)
	if err != nil {
		writeDataPlaneError(w, err)
		return
	}
	if err := schema.ValidateStruct(req); err != nil {
		writeDataPlaneError(w, err)
		return
	}
	quote, _, err := h.media.EstimateMedia(r.Context(), req, raw, keyID)
	if err != nil {
		writeDataPlaneError(w, err)
		return
	}
	schema.WriteJSON(w, http.StatusOK, quote)
}
