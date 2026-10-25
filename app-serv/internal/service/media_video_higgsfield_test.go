// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_video_higgsfield_test.go
// @for       The Higgsfield async dialect: the model path a creation lands on, the status route a poll reads, and the terminal states its answer names.
// @uses      encoding/json, strings, testing, internal/schema.
// @reason    This vendor puts the model in the path rather than the body, and its job states include moderation and cancellation, which are terminal failures no status code implies. Pinning the built URL, the idempotency header, and the state map is what keeps a future refactor from sending a generation to the vendor's root or reading `nsfw` as something a retry fixes.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// TestBuildHiggsfieldCreation pins the path, the rewritten model, the kept
// provider members, and the idempotency header a retried POST needs.
func TestBuildHiggsfieldCreation(t *testing.T) {
	call := MediaCall{Target: "https://api.higgsfield.ai", UpstreamModel: "higgsfield-ai/soul/cinema"}
	request, err := buildHiggsfieldCreation(call, "", []byte(
		`{"model":"higgsfield/higgsfield-ai/soul/cinema","prompt":"a cat","duration":5,"aspect_ratio":"16:9"}`))
	if err != nil {
		t.Fatalf("buildHiggsfieldCreation() error = %v", err)
	}
	if request.Method != "POST" {
		t.Fatalf("method = %q, want POST", request.Method)
	}
	if request.URL != "https://api.higgsfield.ai/higgsfield-ai/soul/cinema" {
		t.Fatalf("url = %q, want the model path under the block's base URL", request.URL)
	}
	if key := request.Headers["Idempotency-Key"]; key == "" {
		t.Fatal("Idempotency-Key is missing: a retried submission would create a second paid job")
	}

	var body map[string]any
	if err := json.Unmarshal(request.Body, &body); err != nil {
		t.Fatalf("decoding the payload: %v", err)
	}
	if body["model"] != "higgsfield-ai/soul/cinema" {
		t.Fatalf("body model = %v, want the upstream path", body["model"])
	}
	if body["duration"] != float64(5) || body["aspect_ratio"] != "16:9" {
		t.Fatalf("body = %v, want the caller's own parameters kept", body)
	}
}

// TestBuildHiggsfieldCreationRefusesAModellessCall pins the loud failure: a
// creation with no model path would otherwise POST to the vendor's root.
func TestBuildHiggsfieldCreationRefusesAModellessCall(t *testing.T) {
	if _, err := buildHiggsfieldCreation(MediaCall{Target: "https://api.higgsfield.ai"}, "", []byte(`{"prompt":"a cat"}`)); err == nil {
		t.Fatal("buildHiggsfieldCreation() accepted a call with no model path")
	}
}

// TestBuildHiggsfieldCreationUsesAUniqueKeyPerCall pins that two submissions do
// not share one idempotency key, which would make the vendor return the first
// job for the second request.
func TestBuildHiggsfieldCreationUsesAUniqueKeyPerCall(t *testing.T) {
	call := MediaCall{Target: "https://api.higgsfield.ai", UpstreamModel: "m"}
	first, err := buildHiggsfieldCreation(call, "", []byte(`{"prompt":"a"}`))
	if err != nil {
		t.Fatalf("buildHiggsfieldCreation() error = %v", err)
	}
	second, err := buildHiggsfieldCreation(call, "", []byte(`{"prompt":"b"}`))
	if err != nil {
		t.Fatalf("buildHiggsfieldCreation() error = %v", err)
	}
	if first.Headers["Idempotency-Key"] == second.Headers["Idempotency-Key"] {
		t.Fatal("two submissions share one idempotency key")
	}
}

// TestBuildHiggsfieldPoll pins the status route and the escaping of an id the
// client carries verbatim.
func TestBuildHiggsfieldPoll(t *testing.T) {
	call := MediaCall{Target: "https://api.higgsfield.ai"}
	request, err := buildHiggsfieldPoll(call, "req/1", nil)
	if err != nil {
		t.Fatalf("buildHiggsfieldPoll() error = %v", err)
	}
	if request.URL != "https://api.higgsfield.ai/requests/req%2F1/status" {
		t.Fatalf("url = %q, want the id escaped as one path segment", request.URL)
	}
	if _, err := buildHiggsfieldPoll(call, "  ", nil); err == nil ||
		!strings.Contains(err.Error(), "request id is required") {
		t.Fatalf("error = %v, want the missing-id refusal", err)
	}
}

// TestReadHiggsfieldVideoJob pins the state vocabulary, including the two
// endings a client must not retry.
func TestReadHiggsfieldVideoJob(t *testing.T) {
	tests := []struct {
		name string
		body string
		// requireTask is true only for a creation answer, which must name the job
		// the client polls with.
		requireTask bool
		wantStatus  string
		wantURL     string
		wantError   string
		wantTask    string
	}{
		{
			name: "a creation names the job", body: `{"request_id":"req-1","status":"queued"}`,
			requireTask: true, wantStatus: schema.VideoJobQueued, wantTask: "req-1",
		},
		{
			name: "a completed clip carries its url", body: `{"status":"completed","video":{"url":"https://cdn/a.mp4"}}`,
			wantStatus: schema.VideoJobSucceeded, wantURL: "https://cdn/a.mp4",
		},
		{
			name: "a failure keeps the vendor message", body: `{"status":"failed","error":"no credits"}`,
			wantStatus: schema.VideoJobFailed, wantError: "no credits",
		},
		{
			name: "a moderation refusal is a failure with a reason", body: `{"status":"nsfw"}`,
			wantStatus: schema.VideoJobFailed, wantError: "the generation ended in the state nsfw",
		},
		{
			name: "a cancellation is a failure", body: `{"status":"canceled","error":"cancelled by user"}`,
			wantStatus: schema.VideoJobFailed, wantError: "cancelled by user",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			job, err := readHiggsfieldVideoJob([]byte(tc.body), tc.requireTask)
			if err != nil {
				t.Fatalf("readHiggsfieldVideoJob() error = %v", err)
			}
			if job.Status != tc.wantStatus || job.URL != tc.wantURL || job.Error != tc.wantError || job.TaskID != tc.wantTask {
				t.Fatalf("job = %+v, want %+v", job, schema.VideoJob{TaskID: tc.wantTask, Status: tc.wantStatus, URL: tc.wantURL, Error: tc.wantError})
			}
		})
	}
}

// TestBuildHiggsfieldCancel pins the stop route: the verb lives on the same job
// path the status read uses, and an id carrying a slash stays one segment.
func TestBuildHiggsfieldCancel(t *testing.T) {
	call := MediaCall{Target: "https://api.higgsfield.ai"}
	request, err := buildHiggsfieldCancel(call, "req-9", nil)
	if err != nil {
		t.Fatalf("buildHiggsfieldCancel() error = %v", err)
	}
	if request.Method != "POST" || request.URL != "https://api.higgsfield.ai/requests/req-9/cancel" {
		t.Fatalf("cancel = %s %s, want the vendor's cancel route", request.Method, request.URL)
	}
	if _, err := buildHiggsfieldCancel(call, "  ", nil); err == nil {
		t.Fatal("buildHiggsfieldCancel() accepted a job with no id")
	}
	escaped, err := buildHiggsfieldCancel(call, "request/1", nil)
	if err != nil {
		t.Fatalf("buildHiggsfieldCancel() error = %v", err)
	}
	if escaped.URL != "https://api.higgsfield.ai/requests/request%2F1/cancel" {
		t.Fatalf("cancel = %s, want the id escaped as one path segment", escaped.URL)
	}
}
