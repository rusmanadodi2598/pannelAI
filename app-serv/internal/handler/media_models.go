// Package handler adapts HTTP requests to service calls.
//
// @file      internal/handler/media_models.go
// @for       GET /api/v1/media-models, the §7.10 catalog of models the media routes can serve.
// @uses      internal/schema, net/http, strings.
// @reason    A client holding a gateway key can list chat models but not the models that draw, animate, or voice, so it either hardcodes a provider table or picks a chat model and gets refused. This route answers that question on the data plane, in the list shape the client already reads.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     handler
// @stability stable
// @since     2026-10-25
package handler

import (
	"net/http"
	"strings"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// MediaModels serves GET /api/v1/media-models?kind=image|video|tts|stt. The kind
// is required: one provider's image models and its voices are different answers,
// and a client asking without one would get a list it cannot use.
func (h *MediaHandler) MediaModels(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorize(w, r); !ok {
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if _, err := schema.DecodeMediaModelQuery(kind); err != nil {
		writeDataPlaneError(w, err)
		return
	}
	list, err := h.media.MediaModels(r.Context(), kind)
	if err != nil {
		writeDataPlaneError(w, err)
		return
	}
	schema.WriteJSON(w, http.StatusOK, list)
}
