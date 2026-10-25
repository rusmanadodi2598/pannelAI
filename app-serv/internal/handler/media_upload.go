// Package handler adapts HTTP requests to service calls.
//
// @file      internal/handler/media_upload.go
// @for       The §7.10 reference-upload route.
// @uses      internal/schema, net/http.
// @reason    The route decodes, authenticates, and answers the public URL the provider now serves. It is JSON in and JSON out on purpose: a desktop client holds a file on disk and a CLI client holds bytes, and neither should have to learn a vendor's presigned-slot dance or hold a credential for a storage host.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     handler
// @stability stable
// @since     2026-10-25
package handler

import (
	"net/http"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// Uploads serves POST /api/v1/media/uploads: it writes one file to the provider's
// own storage and answers the URL it serves.
func (h *MediaHandler) Uploads(w http.ResponseWriter, r *http.Request) {
	keyID, ok := h.authorize(w, r)
	if !ok {
		return
	}
	raw, err := schema.ReadBody(r)
	if err != nil {
		writeDataPlaneError(w, err)
		return
	}
	req, err := schema.DecodeUploadRequest(raw)
	if err != nil {
		writeDataPlaneError(w, err)
		return
	}
	if err := schema.ValidateStruct(req); err != nil {
		writeDataPlaneError(w, err)
		return
	}
	upload, _, err := h.media.UploadMedia(r.Context(), req, keyID)
	if err != nil {
		writeDataPlaneError(w, err)
		return
	}
	schema.WriteJSON(w, http.StatusOK, upload)
}
