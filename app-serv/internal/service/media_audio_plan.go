// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_audio_plan.go
// @for       One table for the speech dialects: what each format sends, how its answer is read, and what the bytes actually are.
// @uses      encoding/json, internal/dataplane, internal/registry, internal/schema, strings.
// @reason    The speech route asked the same three questions in three separate switches, so a new adapter had to be added in three places and a missed one was a silent wrong answer (bytes labelled mp3 that were wav, or an answer read as raw when it carried base64). The image and video routes already answer all three from one table; this is the same shape for audio, with the adapters themselves untouched.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"encoding/json"
	"strings"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// audioPlan is one speech format's dialect.
type audioPlan struct {
	// build shapes the outbound request. A nil builder is the OpenAI body, which
	// is what an undeclared format speaks.
	build func(call MediaCall, req schema.SpeechRequest) (speechPayload, error)
	// read turns the provider's answer into the bytes the route returns. Nil
	// means the answer already is those bytes.
	read mediaAnswerReader
	// outputFormat is the honest label for what the provider sends back. A
	// provider that is asked for one format and returns another is named here
	// rather than described by the caller's request.
	outputFormat string
}

// audioPlans is keyed by the format a provider's block declares. A format the
// table does not name speaks the OpenAI shape, which is the route's own default.
var audioPlans = map[string]audioPlan{
	"":       {build: openaiSpeechPayload},
	"openai": {build: openaiSpeechPayload},
	"nvidia-tts": {
		build: nvidiaSpeechPayload, outputFormat: "wav",
	},
	"cartesia": {
		build: cartesiaSpeechPayload, outputFormat: "mp3",
	},
	"elevenlabs": {
		build: elevenLabsSpeechPayloadFor, read: requireSpeechAudio, outputFormat: "mp3",
	},
	"minimax-tts": {
		build: minimaxSpeechPayload, read: minimaxSpeechAnswer, outputFormat: "mp3",
	},
	"inworld": {
		build: inworldSpeechPayload, read: inworldSpeechAnswer, outputFormat: "mp3",
	},
	"playht": {
		build: playhtSpeechPayload, read: requireSpeechAudio, outputFormat: "mp3",
	},
	"coqui": {
		build: coquiSpeechPayload, read: requireSpeechAudio, outputFormat: "wav",
	},
	"tortoise": {
		build: tortoiseSpeechPayload, read: requireSpeechAudio, outputFormat: "wav",
	},
	"gemini-tts": {
		build: geminiSpeechPayloadFor, read: geminiSpeechAnswer, outputFormat: "wav",
	},
}

// audioPlanFor answers one declared format's dialect, defaulting to OpenAI.
func audioPlanFor(format string) audioPlan {
	if plan, ok := audioPlans[format]; ok {
		return plan
	}
	return audioPlan{build: openaiSpeechPayload}
}

// openaiSpeechPayload is the body this route serves natively, and the answer
// format it follows the caller's own request.
func openaiSpeechPayload(call MediaCall, req schema.SpeechRequest) (speechPayload, error) {
	body, err := json.Marshal(schema.SpeechBody{
		Model:          call.UpstreamModel,
		Input:          req.Input,
		Voice:          schema.SpeechVoice(req),
		ResponseFormat: strings.TrimSpace(req.ResponseFormat),
		Speed:          req.Speed,
	})
	return speechPayload{body: body}, err
}

func nvidiaSpeechPayload(call MediaCall, req schema.SpeechRequest) (speechPayload, error) {
	body, err := json.Marshal(nvidiaSpeechRequest(req, call.UpstreamModel))
	return speechPayload{body: body}, err
}

func cartesiaSpeechPayload(call MediaCall, req schema.SpeechRequest) (speechPayload, error) {
	body, headers := cartesiaSpeechRequest(req, call.UpstreamModel)
	encoded, err := json.Marshal(body)
	return speechPayload{body: encoded, headers: headers}, err
}

func minimaxSpeechPayload(call MediaCall, req schema.SpeechRequest) (speechPayload, error) {
	body, err := json.Marshal(minimaxSpeechRequest(req, call.UpstreamModel))
	return speechPayload{body: body}, err
}

func inworldSpeechPayload(call MediaCall, req schema.SpeechRequest) (speechPayload, error) {
	body, err := json.Marshal(inworldSpeechRequest(req, call.UpstreamModel))
	return speechPayload{body: body}, err
}

func playhtSpeechPayload(call MediaCall, req schema.SpeechRequest) (speechPayload, error) {
	body, err := json.Marshal(playhtSpeechRequest(req, call.UpstreamModel))
	return speechPayload{body: body, headers: map[string]string{"Accept": "audio/mpeg"}}, err
}

// elevenLabsSpeechPayloadFor and geminiSpeechPayloadFor keep the adapters' own
// argument order, which reads (request, call) because both shape the target from
// the voice the request names.
func elevenLabsSpeechPayloadFor(call MediaCall, req schema.SpeechRequest) (speechPayload, error) {
	return elevenLabsSpeechPayload(req, call)
}

func geminiSpeechPayloadFor(call MediaCall, req schema.SpeechRequest) (speechPayload, error) {
	return geminiSpeechPayload(req, call)
}

func coquiSpeechPayload(call MediaCall, req schema.SpeechRequest) (speechPayload, error) {
	body, err := json.Marshal(coquiSpeechRequest(req))
	return speechPayload{body: body}, err
}

func tortoiseSpeechPayload(call MediaCall, req schema.SpeechRequest) (speechPayload, error) {
	body, err := json.Marshal(tortoiseSpeechRequest(req))
	return speechPayload{body: body}, err
}
