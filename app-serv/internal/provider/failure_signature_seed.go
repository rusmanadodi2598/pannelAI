// Package provider implements the per-provider connectors the gateway calls.
//
// @file      internal/provider/failure_signature_seed.go
// @for       The seeded refusal registry: the vendor wordings this gateway has measured in production.
// @uses      internal/domain, net/http, regexp.
// @reason    The signatures are data about vendors, while failure_signature.go is the mechanism that reads them, and AGENTS.md §1.1 budgets a file by lines: keeping the table apart is what lets a new vendor entry land without pushing the registry code past the limit. Every entry here is a refusal that was measured, not guessed.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-10-25
package provider

import (
	"net/http"
	"regexp"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/domain"
)

// The seeded registry. Every entry here is a refusal measured in production:
// a class guessed from the status alone is what parks a spent allowance for five
// minutes and hands it back to the walk to be refused again.
var seedSignatures = []Signature{
	{
		// TH Harbor's throttle. The same vendor's 429 is also its spent
		// allowance, so the two are told apart by their wording and this one
		// keeps the short ceiling, honouring the Retry-After it sends.
		ID:        "tokenharbor.heavy-load",
		Host:      "tokenharbor.ai",
		Status:    http.StatusTooManyRequests,
		Pattern:   regexp.MustCompile(`(?i)under heavy load|slowed down for a few minutes`),
		Class:     domain.FailureRateLimitTemporary,
		Retryable: RetryableAfter(true),
	},
	{
		// TH Harbor's spent free allowance: the body names the reset and the key
		// must not come back before it. Measured 2026-10-15 on four of six keys,
		// each parked for the five-minute ceiling against a stated reset days
		// away, re-burning a walk leg every cycle.
		ID:      "tokenharbor.free-allowance",
		Status:  http.StatusTooManyRequests,
		Pattern: regexp.MustCompile(`(?i)used this period's free allowance`),
		Class:   domain.FailureQuotaExhausted,
		Reset: &ResetParser{
			Pattern: regexp.MustCompile(`starts on (\d{1,2} \w{3} \d{4} at \d{1,2}:\d{2} UTC)`),
			Layout:  "2 Jan 2006 at 15:04 MST",
		},
	},
	{
		// The envelope a Qoder refusal arrives in states a spent account in its
		// own code; the connector has already read it, and the core has been
		// dropping that flag. Recognising it here is what stops a spent Qoder
		// account from being classified as a refused credential.
		ID:    "qoder.envelope.quota",
		Match: func(f Failure) bool { return f.Quota },
		Class: domain.FailureQuotaExhausted,
	},
	{
		// The queue also arrives as a bare HTTP 403 whose body names the code, and a
		// 403 read as an auth failure parks a working credential for an hour. Scoped
		// to that status rather than to a host: intl sits on qoder.sh and CN on
		// qoder.com.cn, and a numeric code this specific travels with its status.
		ID:        "qoder.queue",
		Status:    http.StatusForbidden,
		Pattern:   regexp.MustCompile(`"code"\s*:\s*"?10605`),
		Class:     domain.FailureRateLimitTemporary,
		Retryable: RetryableAfter(true),
	},
	{
		// Google separates a momentary throttle from a spent allowance by the
		// reason it names inside error.details, not by the status: both arrive as
		// 429 or 403. Bare RESOURCE_EXHAUSTED is deliberately absent, since that is
		// the wording of a full pool that frees within seconds and the status rule
		// already parks it on the short ladder.
		ID:        "google.quota-exhausted",
		Host:      "googleapis.com",
		Pattern:   regexp.MustCompile(`(?i)RATE_LIMIT_EXCEEDED|QUOTA_EXHAUSTED|Individual quota reached`),
		Class:     domain.FailureQuotaExhausted,
		Retryable: RetryableAfter(false),
	},
	{
		// OpenCode's free tier answers this gateway rather than this credential:
		// no key on the account can serve it and retrying only spends the walk.
		ID:        "opencode.free-tier-gate",
		Status:    http.StatusBadGateway,
		Pattern:   regexp.MustCompile(`(?i)free tier can only be used from within`),
		Class:     domain.FailureGateBlocked,
		Retryable: RetryableAfter(false),
	},
	{
		// Agnes refuses a paid model on an account with no credit with a bare 403
		// naming the code, measured 2026-10-24 on `agnes-video-2.5` and
		// `agnes-2.5-pro-alpha` while every $0 model on the same key kept serving.
		// A 403 read as an auth failure parks a working credential for an hour and
		// takes the free models down with it, so the refusal is the target's: the
		// key rotates, nothing parks, and the client is told the account is spent.
		ID:       "agnes.model-quota",
		Provider: "agnes",
		Status:   http.StatusForbidden,
		Pattern:  regexp.MustCompile(`(?i)insufficient_user_quota|insufficient user quota`),
		Class:    domain.FailureBillingExhausted,
		Policy: domain.FailureClassPolicy{
			Action: domain.FailureActionRotate,
		},
		Retryable: RetryableAfter(false),
	},
	{
		// Agnes's video queue answers 503 with its own code when it is full,
		// measured 2026-10-24 across twenty attempts over sixteen minutes. The
		// status is an outage shape and the condition is a queue: the vendor's own
		// wording says retry, so the client is told to back off rather than that
		// the upstream broke, and the park is the short one a queue deserves
		// instead of the five-minute rate-limit ladder.
		ID:        "agnes.video-queue-full",
		Provider:  "agnes",
		Status:    http.StatusServiceUnavailable,
		Pattern:   regexp.MustCompile(`(?i)video_queue_full|video queue is full`),
		Class:     domain.FailureRateLimitTemporary,
		Retryable: RetryableAfter(true),
		Policy: domain.FailureClassPolicy{
			Action:          domain.FailureActionPark,
			CooldownSeconds: 15,
		},
	},
}
