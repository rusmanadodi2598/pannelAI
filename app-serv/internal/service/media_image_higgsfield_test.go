// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_image_higgsfield_test.go
// @for       The image route waiting on a Higgsfield drawing job before it answers the caller.
// @uses      context, fmt, internal/dataplane, internal/schema, strings, testing, time.
// @reason    This is the one media route that turns an async provider into a synchronous answer, so the two things worth pinning are that the caller receives the asset rather than a job id, and that a terminal state the vendor names (a moderation refusal) reaches the caller as the vendor's own reason instead of a timeout. The ceiling itself is asserted without waiting on a clock, and the shape dialect is asserted from the caller's body to the payload the upstream sees, because a drawing submitted in the contract's names would silently come back in the vendor's default shape.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// TestMediaCallService_GenerateImageWaitsForAHiggsfieldJob pins the wait: a
// creation, a poll that is still working, and a poll that carries the asset.
func TestMediaCallService_GenerateImageWaitsForAHiggsfieldJob(t *testing.T) {
	svc, caller, router := mediaCallFixture(t)
	caller.answers = []dataplane.MediaResponse{
		{Status: 200, Body: []byte(`{"request_id":"req-9","status":"queued"}`)},
		{Status: 200, Body: []byte(`{"status":"in_progress"}`)},
		{Status: 200, Body: []byte(`{"status":"completed","images":[{"url":"https://cdn.example.com/a.png"}]}`)},
	}

	response, _, err := svc.GenerateImage(context.Background(), schema.ImageRequest{
		Model: "higgsfield/marketing-studio/image", Prompt: "a cat",
	}, []byte(`{"model":"higgsfield/marketing-studio/image","prompt":"a cat","aspect_ratio":"16:9"}`), "gky_test")
	if err != nil {
		t.Fatalf("GenerateImage() error = %v", err)
	}
	if len(response.Data) != 1 || response.Data[0].URL != "https://cdn.example.com/a.png" {
		t.Fatalf("response = %+v, want the finished asset in the OpenAI envelope", response)
	}
	if response.Provider != "higgsfield" || response.Model != "marketing-studio/image" {
		t.Fatalf("response = %+v, want the answering provider stamped", response)
	}
	if len(caller.requests) != 3 {
		t.Fatalf("upstream calls = %d, want one creation and two polls", len(caller.requests))
	}
	poll := caller.requests[1]
	if poll.Method != "GET" || poll.URL != "https://api.higgsfield.ai/requests/req-9/status" {
		t.Fatalf("poll = %s %s, want the status route for the id the creation named", poll.Method, poll.URL)
	}
	// The polls are the gateway waiting on its own account: one client call is one
	// health report, which is the creation's.
	if router.successes != 1 {
		t.Fatalf("health successes = %d, want the creation alone", router.successes)
	}
}

// TestMediaCallService_GenerateImageReportsAHiggsfieldRefusal pins that a terminal
// state the vendor names reaches the caller as that state, not as a timeout.
func TestMediaCallService_GenerateImageReportsAHiggsfieldRefusal(t *testing.T) {
	svc, caller, _ := mediaCallFixture(t)
	caller.answers = []dataplane.MediaResponse{
		{Status: 200, Body: []byte(`{"request_id":"req-9","status":"queued"}`)},
		{Status: 200, Body: []byte(`{"status":"nsfw"}`)},
	}

	_, _, err := svc.GenerateImage(context.Background(), schema.ImageRequest{
		Model: "higgsfield/marketing-studio/image", Prompt: "a cat",
	}, []byte(`{"model":"higgsfield/marketing-studio/image","prompt":"a cat"}`), "gky_test")
	if err == nil || !strings.Contains(err.Error(), "nsfw") {
		t.Fatalf("error = %v, want the vendor's moderation state", err)
	}
	if strings.Contains(err.Error(), "did not finish") {
		t.Fatalf("error = %v, want the refusal rather than a timeout", err)
	}
}

// TestMediaCallService_GenerateImageStopsADrawingWhenThePollBreaks pins that a
// broken status read is not a silent exit: the job keeps running at the vendor,
// so the route asks for the stop before it returns the failure.
func TestMediaCallService_GenerateImageStopsADrawingWhenThePollBreaks(t *testing.T) {
	tests := []struct {
		name    string
		poll    dataplane.MediaResponse
		pollErr error
	}{
		{
			name: "the status route refuses",
			poll: dataplane.MediaResponse{Status: 500, Body: []byte(`{"detail":"status unavailable"}`)},
		},
		{
			name: "the status answer is unreadable",
			poll: dataplane.MediaResponse{Status: 200, Body: []byte(`{"status":"still"`)},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, caller, _ := mediaCallFixture(t)
			caller.answers = []dataplane.MediaResponse{
				{Status: 200, Body: []byte(`{"request_id":"req-9","status":"queued"}`)},
				tc.poll,
				{Status: 200, Body: []byte(`{"status":"canceled"}`)},
			}

			_, _, err := svc.GenerateImage(context.Background(), schema.ImageRequest{
				Model: "higgsfield/marketing-studio/image", Prompt: "a cat",
			}, []byte(`{"model":"higgsfield/marketing-studio/image","prompt":"a cat"}`), "gky_test")
			if err == nil {
				t.Fatal("GenerateImage() served a drawing whose status it could not read")
			}
			if len(caller.requests) != 3 {
				t.Fatalf("upstream calls = %d, want the creation, the poll, and the stop", len(caller.requests))
			}
			stop := caller.requests[2]
			if stop.Method != "POST" || stop.URL != "https://api.higgsfield.ai/requests/req-9/cancel" {
				t.Fatalf("stop = %s %s, want the cancel route for the id the creation named", stop.Method, stop.URL)
			}
		})
	}
}

// TestMediaCallService_GenerateImageStopsADrawingItGaveUpOn pins the money half
// of the wait: when the caller walks away mid-drawing, the route tells the vendor
// to stop, because a job left running finishes and bills.
func TestMediaCallService_GenerateImageStopsADrawingItGaveUpOn(t *testing.T) {
	svc, caller, _ := mediaCallFixture(t)
	caller.answers = []dataplane.MediaResponse{
		{Status: 200, Body: []byte(`{"request_id":"req-9","status":"queued"}`)},
		{Status: 200, Body: []byte(`{"status":"canceled"}`)},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err := svc.GenerateImage(ctx, schema.ImageRequest{
		Model: "higgsfield/marketing-studio/image", Prompt: "a cat",
	}, []byte(`{"model":"higgsfield/marketing-studio/image","prompt":"a cat"}`), "gky_test")
	if err == nil {
		t.Fatal("GenerateImage() served a drawing to a caller that had already left")
	}
	if len(caller.requests) != 2 {
		t.Fatalf("upstream calls = %d, want the creation and the stop", len(caller.requests))
	}
	stop := caller.requests[1]
	if stop.Method != "POST" || stop.URL != "https://api.higgsfield.ai/requests/req-9/cancel" {
		t.Fatalf("stop = %s %s, want the vendor's cancel route for the id the creation named", stop.Method, stop.URL)
	}
}

// TestHiggsfieldImageWait pins that the block's own ceiling owns the wait, and
// that a block naming none falls back to the documented default.
func TestHiggsfieldImageWait(t *testing.T) {
	if got := higgsfieldImageWait(MediaCall{}); got != 5*time.Minute {
		t.Fatalf("higgsfieldImageWait with no ceiling = %v, want the default", got)
	}
	call := MediaCall{}
	call.Media.TimeoutMS = 300000
	if got := higgsfieldImageWait(call); got != 5*time.Minute {
		t.Fatalf("higgsfieldImageWait = %v, want the block's own 300000 ms", got)
	}
}

// TestMediaCallService_GenerateImageSpeaksTheHiggsfieldShape pins the dialect the
// image route applies before it submits: this vendor reads `aspect_ratio` and
// `resolution`, never the contract's `size` or `ratio`, so a caller writing the
// standard still gets the shape it asked for.
func TestMediaCallService_GenerateImageSpeaksTheHiggsfieldShape(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		wantStrings map[string]string
		wantAbsent  []string
	}{
		{
			name:        "a stated ratio becomes the vendor's own name",
			raw:         `{"model":"higgsfield/marketing-studio/image","prompt":"a cat","ratio":"9:16"}`,
			wantStrings: map[string]string{"aspect_ratio": "9:16", "prompt": "a cat"},
			wantAbsent:  []string{"ratio"},
		},
		{
			// The body motionStory sends: an OpenAI pixel box plus the shape
			// it really wants, where the box alone would read as 2:3.
			name:        "a pixel size and a stated ratio keep the stated ratio",
			raw:         `{"model":"higgsfield/marketing-studio/image","prompt":"a cat","n":1,"size":"1024x1536","ratio":"9:16","response_format":"b64_json"}`,
			wantStrings: map[string]string{"aspect_ratio": "9:16"},
			wantAbsent:  []string{"size", "ratio"},
		},
		{
			name:        "a pixel size alone is read for its shape",
			raw:         `{"model":"higgsfield/marketing-studio/image","prompt":"a cat","size":"1536x1024"}`,
			wantStrings: map[string]string{"aspect_ratio": "3:2"},
			wantAbsent:  []string{"size"},
		},
		{
			name:        "the shape the caller spelled wins over the contract's",
			raw:         `{"model":"higgsfield/marketing-studio/image","prompt":"a cat","aspect_ratio":"21:9","ratio":"1:1"}`,
			wantStrings: map[string]string{"aspect_ratio": "21:9", "ratio": "1:1"},
		},
		{
			// A tier is not a pixel box, so nothing can be derived from it and
			// dropping it would lose the request rather than pass it on.
			name:        "a size that names no shape is left in the body",
			raw:         `{"model":"higgsfield/marketing-studio/image","prompt":"a cat","size":"2K"}`,
			wantStrings: map[string]string{"size": "2K"},
			wantAbsent:  []string{"aspect_ratio"},
		},
		{
			// The gateway never guesses a resolution: the catalog spells the same
			// tier `2K` on one model and `2k` on another.
			name:        "a resolution the caller sent is forwarded untouched",
			raw:         `{"model":"higgsfield/marketing-studio/image","prompt":"a cat","ratio":"16:9","resolution":"2k"}`,
			wantStrings: map[string]string{"aspect_ratio": "16:9", "resolution": "2k"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, caller, _ := mediaCallFixture(t)
			caller.answers = []dataplane.MediaResponse{
				{Status: 200, Body: []byte(`{"request_id":"req-9","status":"completed","images":[{"url":"https://cdn.example.com/a.png"}]}`)},
			}

			if _, _, err := svc.GenerateImage(context.Background(), schema.ImageRequest{
				Model: "higgsfield/marketing-studio/image", Prompt: "a cat",
			}, []byte(tc.raw), "gky_test"); err != nil {
				t.Fatalf("GenerateImage() error = %v", err)
			}
			body := decodeJSONMap(t, caller.requests[0].Body)
			for field, want := range tc.wantStrings {
				if got, ok := body[field]; !ok || fmt.Sprint(got) != want {
					t.Fatalf("payload %q = %v (present %v), want %q", field, got, ok, want)
				}
			}
			for _, field := range tc.wantAbsent {
				if _, ok := body[field]; ok {
					t.Fatalf("payload = %v, want member %q gone", body, field)
				}
			}
		})
	}
}
