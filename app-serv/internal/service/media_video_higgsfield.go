// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_video_higgsfield.go
// @for       The Higgsfield async dialect: the model path a generation lands on, the status route that reports it, and the answer readers both kinds share.
// @uses      encoding/json, internal/dataplane, internal/domain, internal/schema, net/url, strings, time.
// @reason    Higgsfield names the model in the request path (`POST /marketing-studio/image/sunburst`) and reports the job at `GET /requests/<id>/status`, which no path append off the generation URL can express. Its answer carries the asset under `video.url` for a clip and `images[].url` for a picture, and its moderation and cancellation states are terminal states the gateway's four cannot guess at, so both are mapped by name here.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// higgsfieldRequestPrefix is where a Higgsfield job is read back, relative to the
// block's own base URL.
const higgsfieldRequestPrefix = "/requests"

// buildHiggsfieldCreation posts a generation to the model path itself. The
// caller's body travels with only its `model` rewritten, because Higgsfield's
// parameter set is per model and the gateway has no copy of it.
func buildHiggsfieldCreation(call MediaCall, _ string, raw []byte) (dataplane.MediaRequest, error) {
	body, err := schema.RewriteVideoModel(raw, call.UpstreamModel)
	if err != nil {
		return dataplane.MediaRequest{}, err
	}
	target, err := higgsfieldModelPath(call)
	if err != nil {
		return dataplane.MediaRequest{}, err
	}
	return dataplane.MediaRequest{
		Method: "POST",
		URL:    target,
		Body:   body,
		// The vendor deduplicates a retried submission on this header, and a
		// retried POST that creates two jobs bills the account twice.
		Headers: map[string]string{"Idempotency-Key": domain.NewULID(time.Now())},
	}, nil
}

// buildHiggsfieldPoll reads one job back from the status route. The id is
// escaped as a single path segment, because the reference's own client runs it
// through encodeURIComponent and an id carrying a slash must not address a
// deeper route.
func buildHiggsfieldPoll(call MediaCall, taskID string, _ []byte) (dataplane.MediaRequest, error) {
	id := strings.TrimSpace(taskID)
	if id == "" {
		return dataplane.MediaRequest{}, dataplane.ValidationError("a Higgsfield request id is required to poll a job")
	}
	// A poll carries no model to address, so the status route hangs off the
	// block's own base URL rather than off the generation path.
	target, err := higgsfieldJobURL(call.Target, id, "status")
	if err != nil {
		return dataplane.MediaRequest{}, err
	}
	return dataplane.MediaRequest{Method: "GET", URL: target}, nil
}

// buildHiggsfieldCancel stops a job the gateway stopped waiting for. The vendor
// keeps drawing until it finishes and bills what it finishes, so a caller that
// timed out or hung up leaves money behind unless the job is told to stop.
func buildHiggsfieldCancel(call MediaCall, taskID string, _ []byte) (dataplane.MediaRequest, error) {
	id := strings.TrimSpace(taskID)
	if id == "" {
		return dataplane.MediaRequest{}, dataplane.ValidationError("a Higgsfield request id is required to cancel a job")
	}
	target, err := higgsfieldJobURL(call.Target, id, "cancel")
	if err != nil {
		return dataplane.MediaRequest{}, err
	}
	return dataplane.MediaRequest{Method: "POST", URL: target}, nil
}

// higgsfieldJobURL appends one request id and the verb that acts on it to the
// block's target. It shapes the URL the way the video poll's own helper does, because
// `url.URL.String()` re-encodes a path that was escaped by hand: the id is placed
// unescaped in Path and escaped in RawPath, so an id carrying a slash stays one
// segment instead of becoming `%252F`.
func higgsfieldJobURL(target, taskID, verb string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(target))
	if err != nil {
		return "", dataplane.ValidationError("the video target could not be read")
	}
	escapedBase := strings.TrimSuffix(parsed.EscapedPath(), "/")
	base := strings.TrimSuffix(parsed.Path, "/")
	parsed.Path = base + higgsfieldRequestPrefix + "/" + taskID + "/" + verb
	parsed.RawPath = escapedBase + higgsfieldRequestPrefix + "/" + url.PathEscape(taskID) + "/" + verb
	return parsed.String(), nil
}

// higgsfieldModelPath addresses one generation: the block's target with the model
// path appended, which is where this vendor's route lives.
func higgsfieldModelPath(call MediaCall) (string, error) {
	if strings.TrimSpace(call.UpstreamModel) == "" {
		return "", dataplane.ValidationError("a Higgsfield generation names no model path")
	}
	return dataplane.MediaPath(call.Target, "/"+call.UpstreamModel)
}

// higgsfieldAnswer is the job shape both kinds share: a creation answers a
// `request_id`, and a status answer carries the asset, the progress, and the
// vendor's own failure text.
type higgsfieldAnswer struct {
	RequestID string `json:"request_id"`
	Status    string `json:"status"`
	Error     string `json:"error"`
	Video     struct {
		URL string `json:"url"`
	} `json:"video"`
	Images []struct {
		URL string `json:"url"`
	} `json:"images"`
}

// higgsfieldVideoStatuses maps the vendor's vocabulary onto the envelope's four
// states. `nsfw` and `canceled` are terminal failures rather than an outage: a
// rejected prompt is not something a retry fixes.
var higgsfieldVideoStatuses = map[string]string{
	"queued":      schema.VideoJobQueued,
	"in_progress": schema.VideoJobInProgress,
	"processing":  schema.VideoJobInProgress,
	"completed":   schema.VideoJobSucceeded,
	"failed":      schema.VideoJobFailed,
	"nsfw":        schema.VideoJobFailed,
	"canceled":    schema.VideoJobFailed,
}

// readHiggsfieldVideoJob reads one clip job.
func readHiggsfieldVideoJob(body []byte, requireTask bool) (schema.VideoJob, error) {
	answer, err := decodeHiggsfieldAnswer(body)
	if err != nil {
		return schema.VideoJob{}, err
	}
	job := schema.VideoJob{
		Status: canonicalVideoStatus(answer.Status, higgsfieldVideoStatuses),
		URL:    answer.Video.URL,
		Error:  higgsfieldFailureText(answer),
	}
	if requireTask && strings.TrimSpace(answer.RequestID) != "" {
		job.TaskID = strings.TrimSpace(answer.RequestID)
	}
	return finishVideoJob(job, requireTask)
}

// decodeHiggsfieldAnswer reads the shared job shape.
func decodeHiggsfieldAnswer(body []byte) (higgsfieldAnswer, error) {
	var answer higgsfieldAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		return higgsfieldAnswer{}, unreadableVideoAnswer(err)
	}
	return answer, nil
}

// higgsfieldFailureText reports why a terminal non-success ended: the vendor's own
// message when it sent one, and the state it named otherwise, so a moderation
// refusal does not reach the client as a failure with no reason.
func higgsfieldFailureText(answer higgsfieldAnswer) string {
	if message := strings.TrimSpace(answer.Error); message != "" {
		return message
	}
	if canonical := higgsfieldVideoStatuses[strings.ToLower(strings.TrimSpace(answer.Status))]; canonical == schema.VideoJobFailed {
		return "the generation ended in the state " + strings.TrimSpace(answer.Status)
	}
	return ""
}
