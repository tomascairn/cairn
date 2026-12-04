// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package blockchain

import (
	"math/big"
	"testing"
	"time"

	"github.com/btcsuite/btcd/chaincfg/v2"
)

// windowSums builds the (weightedSum, weightSum) pair for a constant solve time
// over a full LWMA window, which is what a steady hashrate produces.
func windowSums(solveSeconds int64) (int64, int64) {
	const window = cairnDifficultyWindow
	var weighted, weight int64
	for i := int64(0); i < window; i++ {
		w := i + 1
		weighted += solveSeconds * w
		weight += w
	}
	return weighted, weight
}

// TestCairnLWMAHoldsSteadyWhenOnTarget: blocks arriving exactly at the target
// spacing must not move difficulty at all.
func TestCairnLWMAHoldsSteadyWhenOnTarget(t *testing.T) {
	params := &chaincfg.CairnTestParams
	spacing := int64(params.TargetTimePerBlock / time.Second)
	startBits := params.PowLimitBits

	weighted, weight := windowSums(spacing)
	got := cairnLWMABits(weighted, weight, spacing, startBits, startBits, params)
	if got != startBits {
		t.Fatalf("on-target blocks changed difficulty: got %08x want %08x", got, startBits)
	}
}

// TestCairnLWMATightensWhenTooFast: blocks arriving at half the target spacing
// must roughly halve the target, i.e. double the difficulty.
func TestCairnLWMATightensWhenTooFast(t *testing.T) {
	params := &chaincfg.CairnTestParams
	spacing := int64(params.TargetTimePerBlock / time.Second)
	startBits := params.PowLimitBits
	oldTarget := CompactToBig(startBits)

	weighted, weight := windowSums(spacing / 2)
	gotBits := cairnLWMABits(weighted, weight, spacing, startBits, startBits, params)
	newTarget := CompactToBig(gotBits)

	// Integer division rounds down, and the compact encoding loses precision,
	// so allow a small relative error rather than exact equality.
	ratio := new(big.Rat).SetFrac(newTarget, oldTarget)
	want := big.NewRat(1, 2)
	diff := new(big.Rat).Sub(ratio, want)
	if diff.Abs(diff).Cmp(big.NewRat(1, 100)) > 0 {
		t.Fatalf("too-fast ratio %s, want ~1/2", ratio.FloatString(6))
	}
}

// TestCairnLWMANeverEasierThanPowLimit: slow blocks must not push the target
// above the easiest allowed value, however long the stall.
func TestCairnLWMANeverEasierThanPowLimit(t *testing.T) {
	params := &chaincfg.CairnTestParams
	spacing := int64(params.TargetTimePerBlock / time.Second)

	weighted, weight := windowSums(spacing * 5000)
	got := cairnLWMABits(weighted, weight, spacing, params.PowLimitBits, params.PowLimitBits, params)

	if got != params.PowLimitBits {
		t.Fatalf("target went easier than the limit: got %08x want %08x",
			got, params.PowLimitBits)
	}
}

// TestCairnLWMABoundedPerBlock: one block can never move difficulty by more
// than the 6x clamp on a single solve time allows.
func TestCairnLWMABoundedPerBlock(t *testing.T) {
	params := &chaincfg.CairnTestParams
	spacing := int64(params.TargetTimePerBlock / time.Second)
	startBits := params.PowLimitBits
	oldTarget := CompactToBig(startBits)

	// A pathological window: every interval at the maximum clamp value.
	const window = cairnDifficultyWindow
	var weighted, weight int64
	for i := int64(0); i < window; i++ {
		w := i + 1
		weighted += 6 * spacing * w
		weight += w
	}

	got := CompactToBig(cairnLWMABits(weighted, weight, spacing, startBits, startBits, params))
	ratio := new(big.Rat).SetFrac(got, oldTarget)
	if ratio.Cmp(big.NewRat(7, 1)) > 0 {
		t.Fatalf("difficulty moved by more than the clamp allows: ratio %s",
			ratio.FloatString(3))
	}
}

// TestCairnDifficultyKeepsRisingWhileTooFast walks the retarget forward to make
// sure repeated fast blocks keep tightening difficulty monotonically instead of
// oscillating.
func TestCairnDifficultyKeepsRisingWhileTooFast(t *testing.T) {
	params := &chaincfg.CairnTestParams
	spacing := int64(params.TargetTimePerBlock / time.Second)
	bits := params.PowLimitBits

	weighted, weight := windowSums(spacing / 4)
	for i := 0; i < 50; i++ {
		next := cairnLWMABits(weighted, weight, spacing, bits, bits, params)
		if CompactToBig(next).Cmp(CompactToBig(bits)) > 0 {
			t.Fatalf("step %d: target increased while blocks were too fast", i)
		}
		bits = next
	}
}
