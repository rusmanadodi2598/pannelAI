// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_image_higgsfield.go
// @for       The Higgsfield image dialect: a drawing submitted as a job, and the wait that turns it into the asset the image route owes its caller.
// @uses      context, encoding/json, internal/dataplane, internal/schema, strings, time.
// @reason    This vendor draws through the same async job it animates with, while the image contract answers the picture. The route therefore waits, bounded by the block's own `timeout_ms`, rather than handing the caller a job id it has no route to poll: a client that asked for an image and received a task would have to know this provider's shape, which is the thing the gateway exists to remove.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/schema"
)

// higgsfieldImagePollFirst and higgsfieldImagePollCeiling are the wait between two
// status reads: the vendor's own client starts at two seconds and backs off to ten.
const (
	higgsfieldImagePollFirst   = 2 * time.Second
	higgsfieldImagePollCeiling = 10 * time.Second
	// higgsfieldImageDefaultWait bounds the route when the block declares no
	// timeout of its own.
	higgsfieldImageDefaultWait = 5 * time.Minute
	// higgsfieldCancelWait bounds the stop sent for a drawing nobody waits for.
	higgsfieldCancelWait = 5 * time.Second
)

// buildHiggsfieldImageCreation submits a drawing to the model path, in the
// vendor's own shape names rather than the contract's.
func buildHiggsfieldImageCreation(call MediaCall, raw []byte) (dataplane.MediaRequest, error) {
	body, err := higgsfieldImageBody(raw)
	if err != nil {
		return dataplane.MediaRequest{}, err
	}
	return buildHiggsfieldCreation(call, "", body)
}

// higgsfieldImageBody turns the canonical `ratio`, or a pixel `size` read for its
// nearest named shape, into the `aspect_ratio` this vendor reads, and retires the
// two canonical names once spoken. A `resolution` is never invented: the vendor
// spells one tier `2K` on a model and `2k` on another, and no per-model parameter
// list reaches the gateway, so a guess is a value the model may refuse. Where
// nothing could be derived nothing is translated, so a tier-shaped `size` stays in
// the body rather than being dropped.
func higgsfieldImageBody(raw []byte) ([]byte, error) {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return nil, dataplane.InternalError("the image request could not be read", err)
	}
	_, stated := members["aspect_ratio"]
	ratio := imageRatioOf(jsonStringOf(members["size"]), jsonStringOf(members["ratio"]))
	if !stated && ratio != "" {
		members["aspect_ratio"] = jsonStringOfValue(ratio)
		delete(members, "size")
		delete(members, "ratio")
	}
	encoded, err := json.Marshal(members)
	if err != nil {
		return nil, dataplane.InternalError("the image request could not be built", err)
	}
	return encoded, nil
}

// awaitImageJob reads a submitted drawing until it carries its asset, the vendor
// ends it, or the block's own wait runs out.
//
// The polls go through the caller directly rather than through Perform: one client
// request is one usage row and one log row, and a gateway waiting on its own
// account is not a call the caller made. The health write is left to the creation,
// which is the call that either worked or did not.
func (s *MediaCallService) awaitImageJob(ctx context.Context, call MediaCall, creation []byte) (schema.MediaGenerationResponse, error) {
	job, err := readHiggsfieldVideoJob(creation, true)
	if err != nil {
		return schema.MediaGenerationResponse{}, err
	}
	if strings.TrimSpace(job.TaskID) == "" {
		return schema.MediaGenerationResponse{}, dataplane.InternalError(
			"the image upstream accepted the job but named no job to poll", nil)
	}
	// A status answer repeats no id, so the one the creation named is kept here
	// rather than read back off each answer.
	taskID := strings.TrimSpace(job.TaskID)
	deadline := time.Now().Add(higgsfieldImageWait(call))
	plan := videoPlanFor(call.ProviderID)
	wait := higgsfieldImagePollFirst
	for {
		switch job.Status {
		case schema.VideoJobSucceeded:
			return higgsfieldImageAnswer(creation)
		case schema.VideoJobFailed:
			return schema.MediaGenerationResponse{}, dataplane.UpstreamRejected(502, higgsfieldJobFailure(job))
		}
		if time.Now().After(deadline) {
			message := "the image upstream did not finish the drawing in time"
			if err := s.abandonImageJob(ctx, call, plan, taskID); err != nil {
				message += "; the drawing was left running and may still bill"
			}
			return schema.MediaGenerationResponse{}, dataplane.UpstreamTimeout(message)
		}
		if err := ctx.Err(); err != nil {
			// The caller is gone, so nothing reads an explanation: the stop is
			// attempted and its outcome dropped with the request.
			_ = s.abandonImageJob(ctx, call, plan, taskID)
			return schema.MediaGenerationResponse{}, err
		}
		if !sleepWithin(ctx, wait) {
			_ = s.abandonImageJob(ctx, call, plan, taskID)
			return schema.MediaGenerationResponse{}, context.Cause(ctx)
		}
		request, err := plan.pollRequest(call, taskID)
		if err != nil {
			return schema.MediaGenerationResponse{}, err
		}
		// Every exit below leaves the drawing running at the vendor, so each one
		// asks for the stop before returning: a poll that broke tells us nothing
		// about the job, and an unknown job is still a billable one.
		answer, err := s.caller.Do(ctx, request)
		if err != nil {
			_ = s.abandonImageJob(ctx, call, plan, taskID)
			return schema.MediaGenerationResponse{}, err
		}
		if answer.Status < 200 || answer.Status >= 300 {
			_ = s.abandonImageJob(ctx, call, plan, taskID)
			return schema.MediaGenerationResponse{}, dataplane.UpstreamRejected(
				answer.Status, upstreamMessageOf(answer.Body))
		}
		if job, err = readHiggsfieldVideoJob(answer.Body, false); err != nil {
			_ = s.abandonImageJob(ctx, call, plan, taskID)
			return schema.MediaGenerationResponse{}, err
		}
		creation = answer.Body
		wait = nextHiggsfieldPollWait(wait)
	}
}

// higgsfieldImageAnswer reads the asset out of the answer that carried it: the
// OpenAI envelope the route owes, with the vendor's own URL.
func higgsfieldImageAnswer(body []byte) (schema.MediaGenerationResponse, error) {
	var answer struct {
		Images []struct {
			URL string `json:"url"`
		} `json:"images"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return schema.MediaGenerationResponse{}, dataplane.InternalError("the image answer could not be read", err)
	}
	data := make([]schema.MediaGenerationObject, 0, len(answer.Images))
	for _, image := range answer.Images {
		if url := strings.TrimSpace(image.URL); url != "" {
			data = append(data, schema.MediaGenerationObject{URL: url})
		}
	}
	if len(data) == 0 {
		return schema.MediaGenerationResponse{}, dataplane.InternalError("the image upstream finished with no asset", nil)
	}
	return schema.MediaGenerationResponse{Created: time.Now().Unix(), Data: data}, nil
}

// higgsfieldJobFailure is the reason a finished job is reported with: the vendor's
// own message when it sent one, the state it named otherwise.
func higgsfieldJobFailure(job schema.VideoJob) string {
	if message := strings.TrimSpace(job.Error); message != "" {
		return message
	}
	return "the generation ended in the state " + strings.TrimSpace(job.Status)
}
