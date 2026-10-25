// Package schema holds request/response DTOs and their validation rules.
//
// @file      internal/schema/media_transcription_answer_test.go
// @for       The canonical transcription answer read from each provider's own nesting.
// @uses      strings, testing.
// @reason    Three vendors report the same transcript in three shapes, and the canonical answer is only worth having if a client reads one code path. The cases are the shapes as the providers send them, including the two that report nothing beyond the words: a member a vendor did not state has to stay absent rather than be invented.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     schema
// @stability stable
// @since     2026-10-25
package schema

import (
	"strings"
	"testing"
)

func TestCanonicalTranscription(t *testing.T) {
	tests := []struct {
		name   string
		format string
		body   string
		want   TranscriptionAnswer
	}{
		{
			name:   "openai verbose json carries its own timings",
			format: "openai",
			body:   `{"text":"hello world","language":"en","duration":2.5,"segments":[{"start":0,"end":1.2,"text":"hello"},{"start":1.2,"end":2.5,"text":"world"}]}`,
			want: TranscriptionAnswer{
				Text: "hello world", Language: "en", Duration: 2.5,
				Segments: []TranscriptionSegment{{Start: 0, End: 1.2, Text: "hello"}, {Start: 1.2, End: 2.5, Text: "world"}},
			},
		},
		{
			name:   "a plain text answer is the transcript and nothing else",
			format: "",
			body:   "hello world\n",
			want:   TranscriptionAnswer{Text: "hello world"},
		},
		{
			name:   "deepgram's nesting is read for text, words, and language",
			format: "deepgram",
			body: `{"results":{"channels":[{"alternatives":[{"transcript":"hello world",
				"words":[{"start":0,"end":0.4,"word":"hello"},{"start":0.5,"end":0.9,"word":"world"}]}]}],
				"metadata":{"language":"en","duration":1.1}}}`,
			want: TranscriptionAnswer{
				Text: "hello world", Language: "en", Duration: 1.1,
				Segments: []TranscriptionSegment{{Start: 0, End: 0.4, Text: "hello"}, {Start: 0.5, End: 0.9, Text: "world"}},
			},
		},
		{
			name:   "a deepgram answer with no channel reports nothing",
			format: "deepgram",
			body:   `{"results":{"channels":[]}}`,
			want:   TranscriptionAnswer{},
		},
		{
			name:   "gemini joins the parts of its first candidate",
			format: "gemini-stt",
			body:   `{"candidates":[{"content":{"parts":[{"text":"hello "},{"text":"world"}]}}]}`,
			want:   TranscriptionAnswer{Text: "hello world"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CanonicalTranscription(tc.format, []byte(tc.body))
			if err != nil {
				t.Fatalf("CanonicalTranscription() error = %v", err)
			}
			if got.Text != tc.want.Text || got.Language != tc.want.Language || got.Duration != tc.want.Duration {
				t.Fatalf("answer = %+v, want %+v", got, tc.want)
			}
			if len(got.Segments) != len(tc.want.Segments) {
				t.Fatalf("segments = %+v, want %+v", got.Segments, tc.want.Segments)
			}
			for index, want := range tc.want.Segments {
				if got.Segments[index] != want {
					t.Fatalf("segment %d = %+v, want %+v", index, got.Segments[index], want)
				}
			}
		})
	}
}

// TestCanonicalTranscription_RefusesAMalformedAnswer pins that a body that looks
// like JSON and is not reaches the caller as an internal error rather than as a
// transcript with nothing in it.
func TestCanonicalTranscription_RefusesAMalformedAnswer(t *testing.T) {
	_, err := CanonicalTranscription("openai", []byte(`{"text":"cut`))
	if err == nil {
		t.Fatal("CanonicalTranscription() accepted a malformed answer")
	}
	if !strings.Contains(err.Error(), "could not be read") {
		t.Fatalf("error = %v, want the unreadable answer named", err)
	}
}
