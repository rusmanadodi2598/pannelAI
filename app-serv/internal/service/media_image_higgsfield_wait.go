// Package service implements the management-plane use cases of app-serv.
//
// @file      internal/service/media_image_higgsfield_wait.go
// @for       The wait a Higgsfield drawing is given, and what happens to the job when that wait ends without an asset.
// @uses      context, internal/dataplane, time.
// @reason    A route that holds a caller while a provider works owns two decisions that are not the submission itself: how long to hold, and whether to leave the work running when it stops holding. Keeping them in one file makes the money question visible next to the timeout question instead of split across the package.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package service

import (
	"context"
	"time"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/dataplane"
)

// abandonImageJob tells the vendor to stop a drawing this route gave up on, on a
// context detached from the caller's because the caller has already been answered.
//
// It is best effort and it is not free to skip: the vendor finishes what it was
// told to draw and charges for finishing it, so a timed-out request leaves money
// behind unless someone says stop. A provider whose dialect names no cancel verb
// is not a failure, and the polls write no usage and no health for the same reason
// the polls themselves do not.
func (s *MediaCallService) abandonImageJob(
	ctx context.Context, call MediaCall, plan videoPlan, taskID string,
) error {
	request, canCancel := plan.cancelRequest(call, taskID)
	if !canCancel {
		return nil
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), higgsfieldCancelWait)
	defer cancel()
	answer, err := s.caller.Do(writeCtx, request)
	if err != nil {
		return err
	}
	if answer.Status >= 300 {
		return dataplane.UpstreamRejected(answer.Status, "the vendor refused to stop the drawing")
	}
	return nil
}

// higgsfieldImageWait is the block's own ceiling for one drawing, or the default.
func higgsfieldImageWait(call MediaCall) time.Duration {
	if call.Media.TimeoutMS > 0 {
		return time.Duration(call.Media.TimeoutMS) * time.Millisecond
	}
	return higgsfieldImageDefaultWait
}

// nextHiggsfieldPollWait backs the poll off toward its ceiling.
func nextHiggsfieldPollWait(current time.Duration) time.Duration {
	next := current + current/2
	if next > higgsfieldImagePollCeiling {
		return higgsfieldImagePollCeiling
	}
	return next
}

// sleepWithin sleeps up to the wait, reporting false when the context ended first.
func sleepWithin(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
