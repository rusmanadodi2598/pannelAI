// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_models_test.go
// @for       The media model catalog read from the registry, per kind.
// @uses      context, internal/schema, strings, testing.
// @reason    The catalog's whole value is that a client trusts it: a model offered for a kind the provider cannot serve is a refusal the client walks into, and a model withheld because the provider passes ids through is a capability the client never learns about. Both directions are pinned here, on the fixture's own entries.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"context"
	"strings"
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

func TestMediaCallService_MediaModels(t *testing.T) {
	svc, _, _ := mediaCallFixture(t)
	tests := []struct {
		name     string
		kind     string
		wantIDs  []string
		rejectID string
	}{
		{
			name:    "an image kind answers the image models of providers with an image block",
			kind:    "image",
			wantIDs: []string{"openai/gpt-image-1"},
		},
		{
			name:     "a chat model is not offered for a media kind",
			kind:     "image",
			wantIDs:  []string{"openai/gpt-image-1"},
			rejectID: "openai/gpt-4o",
		},
		{
			name:    "the kind word decides which provider's model reaches the list",
			kind:    "tts",
			wantIDs: []string{"elevenlabs/turbo"},
		},
		{
			// ElevenLabs names a transcription model but declares no stt block,
			// so its route would refuse the very id the catalog would print.
			name:     "a model whose provider declares no block for the kind is withheld",
			kind:     "stt",
			wantIDs:  nil,
			rejectID: "elevenlabs/scribe",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			list, err := svc.MediaModels(context.Background(), tc.kind)
			if err != nil {
				t.Fatalf("MediaModels() error = %v", err)
			}
			if list.Object != "list" {
				t.Fatalf("list object = %q, want the OpenAI list shape", list.Object)
			}
			for _, want := range tc.wantIDs {
				if !containsModel(list.Data, want) {
					t.Fatalf("data = %v, want %q listed", list.Data, want)
				}
			}
			if tc.rejectID != "" && containsModel(list.Data, tc.rejectID) {
				t.Fatalf("data = %v, want %q absent", list.Data, tc.rejectID)
			}
			for _, model := range list.Data {
				if model.Kind != tc.kind || model.Object != "model" || model.OwnedBy == "" {
					t.Fatalf("model = %+v, want the kind echoed, the model object, and its owner", model)
				}
				if !strings.Contains(model.ID, model.OwnedBy+"/") {
					t.Fatalf("model id = %q, want it addressable as %s/<id>", model.ID, model.OwnedBy)
				}
			}
		})
	}
}

// TestMediaCallService_MediaModelsCarriesTheDeclaredParams pins the knob list a
// client reads so it can offer them without a provider table of its own.
func TestMediaCallService_MediaModelsCarriesTheDeclaredParams(t *testing.T) {
	svc, _, _ := mediaCallFixture(t)
	list, err := svc.MediaModels(context.Background(), "image")
	if err != nil {
		t.Fatalf("MediaModels() error = %v", err)
	}
	for _, model := range list.Data {
		if model.ID != "openai/gpt-image-1" {
			continue
		}
		if strings.Join(model.Params, ",") != "size,quality" {
			t.Fatalf("params = %v, want the two the registry declares", model.Params)
		}
		return
	}
	t.Fatal("the image catalog dropped the model the fixture declares")
}

func containsModel(models []schema.MediaModel, id string) bool {
	for _, model := range models {
		if model.ID == id {
			return true
		}
	}
	return false
}
