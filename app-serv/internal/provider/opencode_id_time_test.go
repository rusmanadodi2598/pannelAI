// Package provider defines the plugin seam between the gateway core and one
// upstream provider.
//
// @file      internal/provider/opencode_id_time_test.go
// @for       The time field OpenCode reads back out of an id's first twelve hex characters.
// @uses      fmt, math/big, strconv, strings, testing, time.
// @reason    The upstream decodes that field as `~(time*0x1000 + counter)` on a BigInt and refuses a counter past the small values the CLI sends with 403 FreeTierError. These tests compute the same expression with math/big, an independent formulation, not a copy of the production arithmetic, so the uint64 masking that stands in for arbitrary precision is checked against it rather than against itself. The mint test pins the other half: the clock is the instant the session was minted, not an arbitrary digest.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     util
// @stability stable
// @since     2026-10-14
package provider

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"testing"
	"time"
)

// bigClockHex is the reference's own arithmetic: place the time and its
// sequence in the field, invert when the id descends, keep the low six bytes.
func bigClockHex(time uint64, counter uint64, invert bool) string {
	field := new(big.Int).SetUint64(time)
	field.Mul(field, new(big.Int).SetUint64(openCodeIDClockScale))
	field.Add(field, new(big.Int).SetUint64(counter))
	if invert {
		field.Not(field)
	}
	field.And(field, new(big.Int).SetUint64(openCodeIDClockMask))
	// The reference pads every byte to two hex characters, which is what keeps a
	// clock whose top byte is zero twelve characters wide.
	return fmt.Sprintf("%012x", field)
}

func TestOpenCodeDescendingHex_MatchesTheBigIntArithmetic(t *testing.T) {
	cases := []struct {
		name    string
		time    uint64
		counter uint64
	}{
		{"the smallest field", 0, 1},
		{"a digest-shaped time with the pinned counter", 0x9f3c2a1b4d, 1},
		{"the largest 36-bit time", openCodeIDTimeMask, 1},
		{"a counter that carries into the time bits", 0x9f3c2a1b4d, 5_000},
		{"a clock value the field can only carry masked", 1_700_000_000_000, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := openCodeDescendingHex(tc.time, tc.counter)
			if len(got) != 12 {
				t.Fatalf("openCodeDescendingHex(%d, %d) = %q, want twelve characters", tc.time, tc.counter, got)
			}
			if strings.ToLower(got) != got {
				t.Fatalf("openCodeDescendingHex(%d, %d) = %q, want lowercase hex", tc.time, tc.counter, got)
			}
			if want := bigClockHex(tc.time, tc.counter, true); want != got {
				t.Fatalf("openCodeDescendingHex(%d, %d) = %s, the reference computes %s", tc.time, tc.counter, got, want)
			}
		})
	}
}

func TestOpenCodeClockHex_DescendingIdsSortNewestFirst(t *testing.T) {
	older := openCodeDescendingHex(0x9f3c2a1b4d, 1)
	newer := openCodeDescendingHex(0x9f3c2a1b4e, 1)
	if newer >= older {
		t.Fatalf("a descending session must sort the newer id first: %s is not below %s", newer, older)
	}
}

// TestOpenCodeMintSession_ClockIsTheMintTime pins that a minted session decodes
// to the instant it was minted with the counter the CLI sends, which is the
// shape the upstream checks before it accepts a free-tier session.
func TestOpenCodeMintSession_ClockIsTheMintTime(t *testing.T) {
	now := time.UnixMilli(0x9f3c2a1b4d0)
	id := openCodeMintSession(now)
	if !OpenCodeSessionRE.MatchString(id) {
		t.Fatalf("openCodeMintSession() = %q, want the canonical shape", id)
	}
	field, err := strconv.ParseUint(id[4:16], 16, 64)
	if err != nil {
		t.Fatalf("decoding the clock field: %v", err)
	}
	clock := ^field & openCodeIDClockMask
	if counter := clock % openCodeIDClockScale; counter != 1 {
		t.Fatalf("decoded counter = %d, want the pinned 1", counter)
	}
	want := uint64(now.UnixMilli()) & openCodeIDTimeMask
	if decoded := clock / openCodeIDClockScale; decoded != want {
		t.Fatalf("decoded time = %d, want the mint's %d", decoded, want)
	}
	if openCodeIDTimeBits != 36 {
		t.Fatalf("the time field is %d bits, want the reference's 36", openCodeIDTimeBits)
	}
}
