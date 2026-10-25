// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_call_entries_video_test.go
// @for       The video-job providers the §7.10 async routes read.
// @uses      internal/registry.
// @reason    Every ported video dialect adds one entry, and the combined fixture would push the file that holds them all past the AGENTS.md §1.1 budget. The kinds are split rather than the file: this half is the providers whose generation is a job.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import "github.com/rusmanadodi2598/pannelAI/app-serv/internal/registry"

// mediaCallVideoEntries are the providers whose media kind is an async job.
func mediaCallVideoEntries() []registry.Provider {
	return []registry.Provider{
		{
			// The xAI shape is the default video plan: the creation POST lands
			// on the collection's /generations.
			ID: "xai", Display: registry.Display{Name: "xAI"}, Priority: 14, Category: "apikey",
			Media: registry.MediaConfigs{
				registry.MediaVideo: {
					BaseURL:  "https://api.x.ai/v1/videos",
					AuthType: registry.AuthAPIKey, AuthHeader: "bearer", Format: "openai",
				},
			},
		},
		{
			// tokenrouter declares its collection with the action already in the
			// base URL, so its creation posts there as it stands.
			ID: "tokenrouter", Display: registry.Display{Name: "TokenRouter"}, Priority: 15, Category: "apikey",
			Media: registry.MediaConfigs{
				registry.MediaVideo: {
					BaseURL:  "https://api.tokenrouter.com/v1/video/generations",
					AuthType: registry.AuthAPIKey, AuthHeader: "bearer", Format: "openai",
				},
			},
		},
		{
			// Agnes retrieves a job from /agnesapi on the same host rather than
			// from the create collection, so its dialect carries a poll builder
			// (media_video_agnes.go).
			ID: "agnes", Display: registry.Display{Name: "Agnes AI"}, Priority: 17, Category: "apikey",
			Media: registry.MediaConfigs{
				registry.MediaImage: {
					BaseURL:  "https://apihub.agnes-ai.com/v1/images/generations",
					AuthType: registry.AuthAPIKey, AuthHeader: "bearer", Format: "openai",
					// The knobs Agnes names for itself, which the canonical
					// contract does not: the allowlist lets them through.
					BodyFields: []string{"image", "return_base64", "extra_body"},
				},
				registry.MediaVideo: {
					BaseURL:  "https://apihub.agnes-ai.com/v1/videos",
					AuthType: registry.AuthAPIKey, AuthHeader: "bearer", Format: "openai",
				},
			},
		},
		{
			// Higgsfield draws through the same async job it animates
			// with, so the image route waits (media_image_higgsfield.go).
			ID: "higgsfield", Display: registry.Display{Name: "Higgsfield"}, Priority: 18, Category: "apikey",
			Media: registry.MediaConfigs{
				registry.MediaImage: {
					BaseURL: "https://api.higgsfield.ai", AuthType: registry.AuthAPIKey,
					AuthHeader: "bearer", AuthPrefix: "Key", Format: "higgsfield",
					TimeoutMS: 20000, UploadURL: "/files/generate-upload-url", EstimatePrefix: "/estimate",
					BodyFields: []string{"image_urls", "aspect_ratio", "resolution", "num_images"},
				},
				registry.MediaVideo: {
					BaseURL: "https://api.higgsfield.ai", AuthType: registry.AuthAPIKey,
					AuthHeader: "bearer", AuthPrefix: "Key", Format: "higgsfield",
					PollURL:    "/requests",
					BodyFields: []string{"image_url", "aspect_ratio", "resolution", "duration"},
				},
			},
		},
		{
			// vertex names the project, location, and model in the path and
			// mints a bearer from the stored service-account JSON, so its
			// dialect needs its own request builders (media_video_vertex.go).
			ID: "vertex", Display: registry.Display{Name: "Vertex AI"}, Priority: 16, Category: "freeTier",
			Media: registry.MediaConfigs{
				registry.MediaVideo: {
					BaseURL:  "https://aiplatform.googleapis.com",
					AuthType: registry.AuthServiceAccount, AuthHeader: "bearer", Format: "vertex",
				},
			},
		},
	}
}
