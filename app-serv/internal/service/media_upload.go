// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_upload.go
// @for       The §7.10 reference-upload use case: the provider's presigned slot, the write, and the host rule that bounds it.
// @uses      context, encoding/base64, encoding/json, internal/dataplane, internal/schema, net/url, strings.
// @reason    A client that animates or edits from an image has a file on disk, and the provider wants a URL it can fetch. Doing the exchange here means the client never learns a vendor's upload dance and never holds a credential for a storage host. The write itself goes to an address that came back in an upstream body, which is the one destination shape docs/RULLES/SSRF.md does not cover from the registry, so the route refuses any slot outside the provider's own host or a host the block declares.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// uploadSlotAnswer is the presigned slot a provider hands back.
type uploadSlotAnswer struct {
	PublicURL     string            `json:"public_url"`
	UploadURL     string            `json:"upload_url"`
	UploadHeaders map[string]string `json:"upload_headers"`
}

// UploadMedia writes one file to the provider's own storage and answers the URL it
// serves. The slot exchange is a provider call (usage and health), the write is a
// storage PUT (neither): one upload is one account call, and the bytes crossing to
// a bucket is not a second generation the client should be billed for.
func (s *MediaCallService) UploadMedia(ctx context.Context, req schema.UploadRequest, keyID string) (schema.MediaUpload, dataplane.Outcome, error) {
	kind, err := mediaKindOf(req.Kind)
	if err != nil {
		return schema.MediaUpload{}, dataplane.Outcome{}, err
	}
	call, err := s.preparePinned(ctx, req.Provider, kind, req.EndpointID, keyID)
	if err != nil {
		return schema.MediaUpload{}, dataplane.Outcome{}, err
	}
	slotPath := strings.TrimSpace(call.Media.UploadURL)
	if slotPath == "" {
		return schema.MediaUpload{}, call.Outcome(), dataplane.ProviderNotRoutable(
			"provider " + call.ProviderID + " declares no upload route for " + string(kind))
	}
	payload, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.DataBase64))
	if err != nil || len(payload) == 0 {
		return schema.MediaUpload{}, call.Outcome(), dataplane.ValidationError("data_base64 does not carry a file")
	}
	slot, err := s.requestUploadSlot(ctx, call, slotPath, req.ContentType, keyID)
	if err != nil {
		return schema.MediaUpload{}, call.Outcome(), err
	}
	if err := refuseForeignUpload(call, slot.UploadURL); err != nil {
		return schema.MediaUpload{}, call.Outcome(), err
	}
	if err := s.putUpload(ctx, call, slot, payload, req.ContentType); err != nil {
		return schema.MediaUpload{}, call.Outcome(), err
	}
	return schema.MediaUpload{
		Provider: call.ProviderID, Kind: string(kind), URL: strings.TrimSpace(slot.PublicURL),
		ContentType: req.ContentType, Bytes: len(payload),
	}, call.Outcome(), nil
}

// requestUploadSlot exchanges the file's content type for a presigned slot.
func (s *MediaCallService) requestUploadSlot(ctx context.Context, call MediaCall, slotPath, contentType, keyID string) (uploadSlotAnswer, error) {
	target, err := dataplane.MediaPath(call.Target, slotPath)
	if err != nil {
		return uploadSlotAnswer{}, err
	}
	body, err := json.Marshal(map[string]string{"content_type": contentType})
	if err != nil {
		return uploadSlotAnswer{}, dataplane.InternalError("the upload request could not be built", err)
	}
	answer, err := s.Perform(ctx, call, dataplane.MediaRequest{Method: "POST", URL: target, Body: body}, keyID, nil)
	if err != nil {
		return uploadSlotAnswer{}, err
	}
	var slot uploadSlotAnswer
	if err := json.Unmarshal(answer.Body, &slot); err != nil {
		return uploadSlotAnswer{}, dataplane.InternalError("the upload slot could not be read", err)
	}
	if strings.TrimSpace(slot.PublicURL) == "" || strings.TrimSpace(slot.UploadURL) == "" {
		return uploadSlotAnswer{}, dataplane.UpstreamRejected(502, "the upload slot named no address to write")
	}
	return slot, nil
}

// refuseForeignUpload keeps the write inside the provider's own territory. The
// destination came from an upstream response body rather than the registry, so the
// route accepts only the block's host, a subdomain of it, or a host the block
// declares in `upload_hosts`. Anything else is refused before a byte leaves: an
// upstream that answers an internal address would otherwise be handed the file and
// the slot's headers.
func refuseForeignUpload(call MediaCall, raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" {
		return dataplane.UpstreamRejected(502, "the upload slot could not be read as a URL")
	}
	host := strings.ToLower(parsed.Hostname())
	for _, allowed := range uploadHosts(call) {
		if host == allowed || strings.HasSuffix(host, "."+allowed) {
			return nil
		}
	}
	return dataplane.UpstreamRejected(502, "the upload slot points at a host this provider has not declared")
}

// uploadHosts are the hosts one block may write to: its own base URL host, and the
// storage hosts it declares beside it.
func uploadHosts(call MediaCall) []string {
	hosts := make([]string, 0, len(call.Media.UploadHosts)+1)
	if base, err := url.Parse(strings.TrimSpace(call.BaseURL)); err == nil {
		if host := strings.ToLower(base.Hostname()); host != "" {
			hosts = append(hosts, host)
		}
	}
	for _, declared := range call.Media.UploadHosts {
		if host := strings.ToLower(strings.TrimSpace(declared)); host != "" {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

// putUpload writes the bytes to the slot with the headers the provider asked for.
func (s *MediaCallService) putUpload(ctx context.Context, call MediaCall, slot uploadSlotAnswer, payload []byte, contentType string) error {
	headers := slot.UploadHeaders
	if len(headers) == 0 {
		headers = map[string]string{"Content-Type": contentType}
	}
	request := dataplane.MediaRequest{Method: "PUT", URL: strings.TrimSpace(slot.UploadURL), Body: payload, Headers: headers}
	request.ProviderID = call.ProviderID
	answer, err := s.caller.Do(ctx, request)
	if err != nil {
		return err
	}
	if answer.Status < 200 || answer.Status >= 300 {
		return dataplane.UpstreamRejected(answer.Status, "the upload storage rejected the file")
	}
	return nil
}
