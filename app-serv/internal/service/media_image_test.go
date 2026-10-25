// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_image_test.go
// @for       The image generation payload and its normalization.
// @uses      internal/dataplane, internal/schema, context, encoding/json, strings, testing.
// @reason    The normalization is the part a client depends on: whichever provider answered, `data[0].url` must be where the asset is. The cases pin that, plus the refusals §7.10 owes a client naming a provider the gateway cannot serve. The video route's own cases live in media_video_test.go.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-09-19
package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// minimalImageRaw is the smallest body the route accepts: the handler always
// forwards what the client wrote, so a test that does not care about the payload
// still has to hand the service one.
var minimalImageRaw = []byte(`{"model":"openai/gpt-image-1","prompt":"a cat"}`)

// TestMediaCallService_GenerateImage pins the upstream payload and the
// normalized answer.
func TestMediaCallService_GenerateImage(t *testing.T) {
	svc, caller, _ := mediaCallFixture(t)
	caller.answer = dataplane.MediaResponse{Status: 200, Body: []byte(
		`{"created":1700000000,"data":[{"url":"https://img.example.com/a.png","revised_prompt":"a cat","width":1024}]}`)}

	raw := []byte(`{"model":"openai/gpt-image-1","prompt":"a cat","n":2,"size":"1024x1024",` +
		`"ratio":"1:1","quality":"hd","response_format":"b64_json","seed":7,"reference_images":["https://img.example.com/ref.png"]}`)
	response, outcome, err := svc.GenerateImage(context.Background(), schema.ImageRequest{
		Model: "openai/gpt-image-1", Prompt: "a cat",
	}, raw, "")
	if err != nil {
		t.Fatalf("GenerateImage() error = %v", err)
	}
	if response.Created != 1700000000 || len(response.Data) != 1 ||
		response.Data[0].URL != "https://img.example.com/a.png" || response.Data[0].Width != 1024 {
		t.Fatalf("response = %+v, want the normalized envelope", response)
	}
	// The envelope names who answered, so a client can report a result without
	// guessing which provider the gateway walked to.
	if response.Provider != "openai" || response.Model != "gpt-image-1" {
		t.Fatalf("response = %+v, want the answering provider and model stamped", response)
	}
	// The outcome is the accounting identity: the upstream model, not the
	// client's `provider/model` string.
	if outcome.ProviderID != "openai" || outcome.Model != "gpt-image-1" {
		t.Fatalf("outcome = %+v, want the provider and the upstream model", outcome)
	}

	body := decodeJSONMap(t, caller.requests[0].Body)
	if body["model"] != "gpt-image-1" || body["prompt"] != "a cat" {
		t.Fatalf("body = %+v, want the model rewritten and the prompt kept", body)
	}
	for _, field := range []string{"n", "size", "ratio", "quality", "response_format", "seed", "reference_images"} {
		if _, ok := body[field]; !ok {
			t.Fatalf("body = %+v, want the canonical member %q to travel", body, field)
		}
	}
}

// TestMediaCallService_GenerateImageCarriesOnlyDeclaredProviderFields pins the
// rule that replaces the old typed body: a member the block declares reaches the
// upstream, and one it does not is dropped rather than sent to an API that would
// read it as a wrong request.
func TestMediaCallService_GenerateImageCarriesOnlyDeclaredProviderFields(t *testing.T) {
	svc, caller, _ := mediaCallFixture(t)
	caller.answer = dataplane.MediaResponse{Status: 200, Body: []byte(`{"created":1,"data":[]}`)}

	// The openai image block of the fixture declares `background` (media_call_entries_test.go).
	raw := []byte(`{"model":"openai/gpt-image-1","prompt":"a cat","background":"transparent","mystery":true}`)
	if _, _, err := svc.GenerateImage(context.Background(), schema.ImageRequest{
		Model: "openai/gpt-image-1", Prompt: "a cat",
	}, raw, ""); err != nil {
		t.Fatalf("GenerateImage() error = %v", err)
	}
	body := decodeJSONMap(t, caller.requests[0].Body)
	if body["background"] != "transparent" {
		t.Fatalf("body = %+v, want the declared provider field forwarded", body)
	}
	if _, ok := body["mystery"]; ok {
		t.Fatalf("body = %+v, want the undeclared member dropped", body)
	}
}

// decodeJSONMap reads one captured request body as a generic object.
func decodeJSONMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decoding the upstream body: %v", err)
	}
	return body
}

// TestMediaCallService_GenerateImageRefusesANonJSONAnswer pins that a 200 that
// is not a generation answer is reported as a gateway failure rather than
// forwarded: a proxy's error page would otherwise reach the client as a result.
func TestMediaCallService_GenerateImageRefusesANonJSONAnswer(t *testing.T) {
	svc, caller, _ := mediaCallFixture(t)
	caller.answer = dataplane.MediaResponse{Status: 200, Body: []byte("<html>gateway</html>")}

	_, _, err := svc.GenerateImage(context.Background(), schema.ImageRequest{
		Model: "openai/gpt-image-1", Prompt: "a cat",
	}, minimalImageRaw, "")
	if err == nil || !strings.Contains(err.Error(), "could not be read") {
		t.Fatalf("error = %v, want the unreadable-answer refusal", err)
	}
}

// TestMediaCallService_GenerateImageEmptyData pins that an answer with no
// assets normalizes to an empty list rather than a null one, so a client
// iterating `data` never sees a nil.
func TestMediaCallService_GenerateImageEmptyData(t *testing.T) {
	svc, caller, _ := mediaCallFixture(t)
	caller.answer = dataplane.MediaResponse{Status: 200, Body: []byte(`{"created":1}`)}

	response, _, err := svc.GenerateImage(context.Background(), schema.ImageRequest{
		Model: "openai/gpt-image-1", Prompt: "a cat",
	}, minimalImageRaw, "")
	if err != nil {
		t.Fatalf("GenerateImage() error = %v", err)
	}
	if response.Data == nil || len(response.Data) != 0 {
		t.Fatalf("data = %v, want an empty list", response.Data)
	}
	if !strings.Contains(mustJSON(t, response), `"data":[]`) {
		t.Fatalf("response = %s, want an empty data array on the wire", mustJSON(t, response))
	}
}

// TestMediaCallService_GenerateImageRefusesWithoutADeclaration pins §7.10's
// refusal for a kind a provider does not declare: the refusal names the
// provider rather than looking like an upstream outage.
func TestMediaCallService_GenerateImageRefusesWithoutADeclaration(t *testing.T) {
	svc, _, _ := mediaCallFixture(t)
	_, _, err := svc.GenerateImage(context.Background(), schema.ImageRequest{
		Model: "cartesia/sonic-2", Prompt: "a cat",
	}, minimalImageRaw, "")
	if err == nil || !strings.Contains(err.Error(), "does not offer image") {
		t.Fatalf("error = %v, want the not-routable refusal", err)
	}
}

// mustJSON renders a value as JSON for an assertion message.
func mustJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshalling for the message: %v", err)
	}
	return string(encoded)
}
