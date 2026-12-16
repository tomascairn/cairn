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

// cairnStallTestChain walks the real retarget function up to height, arriving
// on the target spacing until fastFrom and at one second per block after it.
// The fast tail is what a burst of hashrate looks like to LWMA: difficulty
// climbs and, with nobody left to find the next block, would stay there.
func cairnStallTestChain(t *testing.T, params *chaincfg.Params, height, fastFrom int32) *lwmaNode {
	t.Helper()
	ctx := stubChainCtx{params: params}
	const start = int64(1_700_000_000)
	spacing := int64(params.TargetTimePerBlock / time.Second)

	ts := start
	tip := &lwmaNode{ts: start, bits: params.PowLimitBits, height: 0}
	for h := int32(1); h <= height; h++ {
		solve := spacing
		if h >= fastFrom {
			solve = 1
		}
		ts += solve
		bits, err := cairnNextRequiredDifficulty(tip, time.Unix(ts, 0), ctx)
		if err != nil {
			t.Fatalf("height %d: %v", h, err)
		}
		tip = &lwmaNode{ts: ts, bits: bits, height: h, parent: tip}
	}
	return tip
}

// TestCairnStallRule pins the emergency floor added at CairnStallHeight: a
// chain that has gone quiet for CairnStallTime may mine its next block at the
// minimum difficulty, but only at or above the fork height, and a block that
// arrives on time still gets the LWMA answer.
func TestCairnStallRule(t *testing.T) {
	params := &chaincfg.CairnParams
	ctx := stubChainCtx{params: params}

	// The last half window is fast, so difficulty is well above the minimum
	// by the time the chain reaches the fork height.
	fastFrom := chaincfg.CairnStallHeight - 1 - int32(cairnDifficultyWindow)/2
	tip := cairnStallTestChain(t, params, chaincfg.CairnStallHeight-1, fastFrom)

	limit := CompactToBig(params.PowLimitBits)
	if CompactToBig(tip.Bits()).Cmp(limit) >= 0 {
		t.Fatalf("chain below the fork did not tighten: bits %08x", tip.Bits())
	}

	stalled := time.Unix(tip.Timestamp()+int64(chaincfg.CairnStallTime/time.Second)+1, 0)

	// One block below the fork: the rule does not exist, the stalled block
	// still gets the LWMA difficulty.
	before, err := cairnNextRequiredDifficulty(tip.parent, stalled, ctx)
	if err != nil {
		t.Fatalf("below fork: %v", err)
	}
	if before == params.PowLimitBits {
		t.Fatalf("stall rule applied below the fork height: got %08x", before)
	}

	// At the fork height, a stalled block may be mined at the minimum.
	after, err := cairnNextRequiredDifficulty(tip, stalled, ctx)
	if err != nil {
		t.Fatalf("at fork: %v", err)
	}
	if after != params.PowLimitBits {
		t.Fatalf("stalled block at fork height: got %08x want %08x",
			after, params.PowLimitBits)
	}

	// A block that arrives promptly still gets the LWMA difficulty.
	onTime, err := cairnNextRequiredDifficulty(tip, time.Unix(tip.Timestamp()+60, 0), ctx)
	if err != nil {
		t.Fatalf("on time: %v", err)
	}
	if onTime == params.PowLimitBits {
		t.Fatalf("non-stalled block got the minimum difficulty")
	}
}

// TestCairnStallWindowResets: a block mined after a stall restarts the
// difficulty window, so the spike that caused the stall cannot ask the next
// block to be as hard as the one nobody could find.
func TestCairnStallWindowResets(t *testing.T) {
	params := &chaincfg.CairnParams
	ctx := stubChainCtx{params: params}

	fastFrom := chaincfg.CairnStallHeight - 1 - int32(cairnDifficultyWindow)/2
	tip := cairnStallTestChain(t, params, chaincfg.CairnStallHeight-1, fastFrom)
	if CompactToBig(tip.Bits()).Cmp(CompactToBig(params.PowLimitBits)) >= 0 {
		t.Fatalf("chain below the fork did not tighten: bits %08x", tip.Bits())
	}

	// Block 727 follows a stall, so it gets the minimum difficulty.
	stallTS := tip.Timestamp() + int64(chaincfg.CairnStallTime/time.Second) + 1
	bits727, err := cairnNextRequiredDifficulty(tip, time.Unix(stallTS, 0), ctx)
	if err != nil {
		t.Fatalf("block 727: %v", err)
	}
	if bits727 != params.PowLimitBits {
		t.Fatalf("block 727 after a stall: got %08x want %08x",
			bits727, params.PowLimitBits)
	}
	n727 := &lwmaNode{ts: stallTS, bits: bits727,
		height: chaincfg.CairnStallHeight, parent: tip}

	// The next block must come back at the minimum difficulty, not at the
	// difficulty the pre-stall window would ask for.
	nextTS := stallTS + int64(params.TargetTimePerBlock/time.Second)
	bits728, err := cairnNextRequiredDifficulty(n727, time.Unix(nextTS, 0), ctx)
	if err != nil {
		t.Fatalf("block 728: %v", err)
	}
	if bits728 != params.PowLimitBits {
		t.Fatalf("window did not reset at the stall block: block 728 got %08x want %08x",
			bits728, params.PowLimitBits)
	}
}
