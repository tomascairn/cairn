// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package blockchain

import (
	"math"
	"testing"

	"github.com/btcsuite/btcd/chaincfg/v2"
)

// TestCairnSubsidyVectors pins Cairn's issuance curve.
//
// These numbers are consensus. The curve is evaluated in integer arithmetic, so
// they cannot move with a compiler or an architecture, but a change to the
// arithmetic would move them, and this is where it shows up.
func TestCairnSubsidyVectors(t *testing.T) {
	t.Parallel()

	vectors := []struct {
		height int32
		want   int64
	}{
		{0, 5_000_000_000},         // 50.000000 CRN
		{1, 4_999_988_095},         // 49.999881 CRN
		{2, 4_999_976_191},         // 49.999762 CRN
		{210_000, 3_032_653_299},   // 30.326533 CRN
		{420_000, 1_839_397_206},   // 18.393972 CRN
		{1_470_000, 200_000_000},   // 2.000000 CRN, floor
		{2_100_000, 200_000_000},   // floor holds
	}

	for _, v := range vectors {
		got := CalcBlockSubsidy(v.height, &chaincfg.CairnParams)
		if got != v.want {
			t.Errorf("height %d: got %d pebbles, want %d", v.height, got, v.want)
		}
	}
}

// TestCairnFloorFirstReached documents the exact height at which the curve
// stops decaying. The floor is a design promise, so its position should not
// drift silently.
func TestCairnFloorFirstReached(t *testing.T) {
	t.Parallel()

	const want = 1_351_928
	for h := int32(0); h <= want; h++ {
		if cairnSubsidy(h) == cairnFloorSubsidy {
			if h != want {
				t.Errorf("floor first reached at %d, want %d", h, want)
			}
			return
		}
	}
	t.Fatalf("floor never reached before height %d", want)
}

// TestCairnSubsidyIsMonotone checks the curve never increases: an issuance
// function that goes up would let a miner re-mine an old height for profit.
func TestCairnSubsidyIsMonotone(t *testing.T) {
	t.Parallel()

	prev := cairnSubsidy(0)
	for h := int32(1); h < 200_000; h++ {
		cur := cairnSubsidy(h)
		if cur > prev {
			t.Fatalf("subsidy increased at height %d: %d > %d", h, cur, prev)
		}
		prev = cur
	}
}

// TestBitcoinScheduleUnchanged guards the fork boundary: the reference
// networks must keep their halving schedule.
func TestBitcoinScheduleUnchanged(t *testing.T) {
	t.Parallel()

	const firstEra = int64(5_000_000_000) // 50 CRN in pebbles

	if got := CalcBlockSubsidy(0, &chaincfg.MainNetParams); got != firstEra {
		t.Errorf("mainnet height 0: got %d, want %d", got, firstEra)
	}
	if got := CalcBlockSubsidy(210_000, &chaincfg.MainNetParams); got != firstEra/2 {
		t.Errorf("mainnet height 210000: got %d, want %d", got, firstEra/2)
	}
}

// TestCairnSubsidyMatchesFloatReference checks the integer curve against the
// floating point formula it replaced, at every height up to the point where the
// floor takes over. The two agree everywhere, which is what makes the switch to
// integer arithmetic a refactor rather than a change in what the chain pays.
func TestCairnSubsidyMatchesFloatReference(t *testing.T) {
	t.Parallel()

	reference := func(height int32) int64 {
		b := float64(baseSubsidy) * math.Exp(-float64(height)/cairnTimeConstantBlocks)
		if b < float64(cairnFloorSubsidy) {
			return cairnFloorSubsidy
		}
		return int64(b + 0.5)
	}

	for h := int32(0); h <= 1_500_000; h++ {
		if got, want := cairnSubsidy(h), reference(h); got != want {
			t.Fatalf("height %d: integer %d, float %d", h, got, want)
		}
	}
}
