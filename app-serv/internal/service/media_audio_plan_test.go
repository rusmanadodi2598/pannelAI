// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_audio_plan_test.go
// @for       The speech dialect table covering every format the media gate accepts.
// @uses      internal/domain, testing.
// @reason    The gate and the table answer two different questions, and only together they are safe: a format the gate accepts but the table does not name falls back to the OpenAI body, which for a provider like ElevenLabs means a payload its API cannot read and a failure that looks like the vendor's. This test makes that gap a build failure instead of a production surprise.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
)

// TestAudioPlans_CoverEveryAcceptedSpeechFormat walks the formats the gate lets
// through and requires each one a builder.
func TestAudioPlans_CoverEveryAcceptedSpeechFormat(t *testing.T) {
	formats := []string{
		"", "openai",
		"nvidia-tts", "cartesia", "elevenlabs", "minimax-tts", "inworld",
		"playht", "coqui", "tortoise", "gemini-tts",
	}
	for _, format := range formats {
		if !mediaFormatSupported(domain.MediaKindTTS, format) {
			t.Errorf("format %q is expected to be served for tts but the gate refuses it", format)
			continue
		}
		plan, ok := audioPlans[format]
		if !ok || plan.build == nil {
			t.Errorf("format %q has no speech plan: the route would send it the OpenAI body", format)
		}
	}
}

// TestAudioPlanFor_UnknownFormatFallsBackToOpenAI pins the default: a format the
// gate somehow accepted still speaks the route's own shape.
func TestAudioPlanFor_UnknownFormatFallsBackToOpenAI(t *testing.T) {
	plan := audioPlanFor("something-new")
	if plan.build == nil {
		t.Fatal("an unknown format has no builder, so the route could not shape its request")
	}
	if plan.outputFormat != "" || plan.read != nil {
		t.Fatalf("plan = %+v, want the OpenAI default: no claimed output format, no reader", plan)
	}
}
