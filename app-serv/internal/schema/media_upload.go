// Package schema holds request/response DTOs and their validation rules.
//
// @file      internal/schema/media_upload.go
// @for       The reference-upload contract of SPEC-API-001 §7.10: the bytes a caller hands over and the public URL the provider now serves.
// @uses      encoding/json, internal/domain.
// @reason    A provider that animates or edits from an image needs that image at a URL it can fetch, and a desktop client has a file on disk instead. The gateway takes the bytes, performs the vendor's presigned-slot exchange, and returns the URL, so the client never learns the vendor's upload dance and never holds a second credential for a storage host.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     schema
// @stability stable
// @since     2026-10-25
package schema

import (
	"encoding/json"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
)

// UploadRequest is the body of POST /api/v1/media/uploads. `kind` names the media
// block that owns the upload route, and `data_base64` is the file itself: the
// route is JSON in and JSON out so a CLI client needs no multipart handling.
type UploadRequest struct {
	Provider    string `json:"provider" validate:"required,min=1,max=120"`
	Kind        string `json:"kind" validate:"required,oneof=image video"`
	EndpointID  string `json:"endpoint,omitempty" validate:"omitempty,max=120"`
	ContentType string `json:"content_type" validate:"required,min=4,max=80"`
	DataBase64  string `json:"data_base64" validate:"required,min=16"`
}

// MediaUpload is the asset the provider now serves. Bytes reports what was
// written, which is how a client checks the vendor stored the whole file.
type MediaUpload struct {
	Provider    string `json:"provider"`
	Kind        string `json:"kind"`
	URL         string `json:"url"`
	ContentType string `json:"content_type,omitempty"`
	Bytes       int    `json:"bytes"`
}

// DecodeUploadRequest decodes an upload body into its typed contract.
func DecodeUploadRequest(raw []byte) (UploadRequest, error) {
	var req UploadRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return UploadRequest{}, domain.NewValidationError("invalid request body: " + jsonErrorTail(err))
	}
	return req, nil
}
