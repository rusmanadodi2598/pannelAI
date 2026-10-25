// Package schema holds request/response DTOs and their validation rules.
//
// @file      internal/schema/media_transcription_answer.go
// @for       The canonical transcription answer of SPEC-API-001 §7.10: one shape for what was said, in which language, over how long, and when.
// @uses      encoding/json, internal/domain, strings.
// @reason    Every speech-to-text provider answers in its own nesting: OpenAI's verbose JSON carries segments, Deepgram buries the transcript under results.channels[0].alternatives[0] and its language under metadata, and Gemini answers a generateContent body. A client that has to read three shapes cannot caption a video, so the route answers one shape when asked, and a provider that reports nothing leaves the member absent rather than guessed at.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     schema
// @stability stable
// @since     2026-10-25
package schema

import (
	"encoding/json"
	"strings"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
)

// TranscriptionSegment is one timed piece of the transcript. A provider that
// names no times answers with no segments rather than one whole-file segment,
// because "0 to the end" is a claim the vendor did not make.
type TranscriptionSegment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

// TranscriptionAnswer is what POST /api/v1/audio/transcriptions answers when the
// caller asks for the canonical shape with `?canonical=true`. Provider and Model
// name who answered, so a client can keep working when the gateway changes.
type TranscriptionAnswer struct {
	Text     string                 `json:"text"`
	Language string                 `json:"language,omitempty"`
	Duration float64                `json:"duration,omitempty"`
	Segments []TranscriptionSegment `json:"segments,omitempty"`
	Provider string                 `json:"provider,omitempty"`
	Model    string                 `json:"model,omitempty"`
}

// canonicalAnswer is the union of the shapes the accepted speech-to-text formats
// answer with. Each reader fills what its vendor actually reports and leaves the
// rest alone.
type canonicalAnswer struct {
	Text     string  `json:"text"`
	Language string  `json:"language"`
	Duration float64 `json:"duration"`
	Segments []struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
	} `json:"segments"`
	Results *struct {
		Channels []struct {
			Alternatives []struct {
				Transcript string `json:"transcript"`
				Words      []struct {
					Start float64 `json:"start"`
					End   float64 `json:"end"`
					Word  string  `json:"word"`
				} `json:"words"`
			} `json:"alternatives"`
		} `json:"channels"`
		Metadata *struct {
			Language string  `json:"language"`
			Duration float64 `json:"duration"`
		} `json:"metadata"`
	} `json:"results"`
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

// CanonicalTranscription reads one provider's answer as the canonical shape. The
// format is the registry's own spelling for the kind's block, so a provider that
// declares none is read as OpenAI, which is the same rule the request side follows.
//
// A body that opens like JSON but does not parse is refused rather than handed
// back as a transcript: a truncated answer read as text turns a broken upstream
// into a successful call whose words are braces.
func CanonicalTranscription(format string, body []byte) (TranscriptionAnswer, error) {
	trimmed := strings.TrimSpace(string(body))
	if !TranscriptionJSON(body) {
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			return TranscriptionAnswer{}, domain.NewInternalError("the transcription answer could not be read: it is not complete JSON")
		}
		return TranscriptionAnswer{Text: trimmed}, nil
	}
	var upstream canonicalAnswer
	if err := json.Unmarshal(body, &upstream); err != nil {
		return TranscriptionAnswer{}, domain.NewInternalError("the transcription answer could not be read: " + jsonErrorTail(err))
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "deepgram":
		return deepgramCanonical(upstream), nil
	case "gemini-stt":
		return geminiCanonical(upstream), nil
	default:
		return openAICanonical(upstream), nil
	}
}

// openAICanonical reads the verbose JSON every OpenAI-shaped whisper endpoint
// answers with. The plain `text` format is handled before this function runs: it
// is not JSON, so its whole body is the transcript.
func openAICanonical(upstream canonicalAnswer) TranscriptionAnswer {
	answer := TranscriptionAnswer{
		Text:     upstream.Text,
		Language: strings.TrimSpace(upstream.Language),
		Duration: upstream.Duration,
	}
	for _, segment := range upstream.Segments {
		answer.Segments = append(answer.Segments, TranscriptionSegment{
			Start: segment.Start, End: segment.End, Text: segment.Text,
		})
	}
	return answer
}

// deepgramCanonical reads the nesting Deepgram answers with: the transcript under
// the first channel's first alternative, its words as timed segments, and the
// detected language beside the audio length in metadata.
func deepgramCanonical(upstream canonicalAnswer) TranscriptionAnswer {
	answer := TranscriptionAnswer{}
	if upstream.Results == nil {
		return answer
	}
	if upstream.Results.Metadata != nil {
		answer.Language = strings.TrimSpace(upstream.Results.Metadata.Language)
		answer.Duration = upstream.Results.Metadata.Duration
	}
	if len(upstream.Results.Channels) == 0 || len(upstream.Results.Channels[0].Alternatives) == 0 {
		return answer
	}
	alternative := upstream.Results.Channels[0].Alternatives[0]
	answer.Text = alternative.Transcript
	for _, word := range alternative.Words {
		answer.Segments = append(answer.Segments, TranscriptionSegment{
			Start: word.Start, End: word.End, Text: word.Word,
		})
	}
	return answer
}

// geminiCanonical joins the text parts of the first candidate, which is the same
// reading the route's own Gemini adapter applies. Gemini names no language,
// length, or timing for this surface, so those members stay absent rather than
// being invented from the audio's own duration.
func geminiCanonical(upstream canonicalAnswer) TranscriptionAnswer {
	answer := TranscriptionAnswer{}
	if len(upstream.Candidates) == 0 {
		return answer
	}
	var builder strings.Builder
	for _, part := range upstream.Candidates[0].Content.Parts {
		builder.WriteString(part.Text)
	}
	answer.Text = builder.String()
	return answer
}
