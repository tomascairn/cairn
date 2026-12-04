// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package blockchain

import (
	"math"
	"testing"
)

// closedFormSubsidy is the expression the whitepaper prints,
// max(50 * exp(-h/420000), 2) CRN, evaluated in float64 and rounded to pebbles.
func closedFormSubsidy(height int32) int64 {
	v := 50.0 * math.Exp(-float64(height)/float64(cairnTimeConstantBlocks))
	p := math.Round(v * 1e8)
	if p < float64(cairnFloorSubsidy) {
		return cairnFloorSubsidy
	}
	return int64(p)
}

// TestSubsidyMatchesClosedForm compares the integer schedule the node enforces
// against the expression the paper prints. Consensus must not depend on
// floating point, so the integer series is canonical; this test is what keeps
// the paper's table honest about it.
func TestSubsidyMatchesClosedForm(t *testing.T) {
	const last = 1_900_000

	var (
		worstDiff int64
		worstAt   int32
		mismatch  int
		total     int64
		floorAt   int32 = -1
		crossAt   int32 = -1
		sum21m    int64
	)

	for h := int32(0); h <= last; h++ {
		got := cairnSubsidy(h)
		want := closedFormSubsidy(h)

		diff := got - want
		if diff < 0 {
			diff = -diff
		}
		if diff > worstDiff {
			worstDiff, worstAt = diff, h
		}
		if got != want {
			mismatch++
		}

		total += got
		if floorAt < 0 && got == cairnFloorSubsidy {
			floorAt = h
		}
		if crossAt < 0 && total >= 21_000_000*1e8 {
			crossAt = h
			sum21m = total
		}
	}

	t.Logf("largest difference from the closed form: %d pebbles at height %d",
		worstDiff, worstAt)
	t.Logf("heights where the two agree exactly: %d of %d", last+1-int32(mismatch), last+1)
	t.Logf("subsidy at 210,000: %.8f CRN", float64(cairnSubsidy(210_000))/1e8)
	t.Logf("subsidy at 420,000: %.8f CRN", float64(cairnSubsidy(420_000))/1e8)
	t.Logf("floor first reached at height %d; supply there %.2f CRN",
		floorAt, float64(cumulativeAt(floorAt))/1e8)
	t.Logf("supply crosses 21,000,000 at height %d (%.2f CRN)",
		crossAt, float64(sum21m)/1e8)
	t.Logf("supply at height %d: %.2f CRN", last, float64(total)/1e8)

	// One pebble of rounding is the most the two forms may differ: anything
	// more means the integer series is not the expression the paper prints.
	if worstDiff > 1 {
		t.Fatalf("integer schedule departs from the closed form by %d pebbles "+
			"at height %d", worstDiff, worstAt)
	}
}

func cumulativeAt(height int32) int64 {
	var total int64
	for h := int32(0); h <= height; h++ {
		total += cairnSubsidy(h)
	}
	return total
}

// TestSubsidyMilestones pins the numbers the whitepaper quotes, so a change to
// the schedule cannot silently leave the paper describing a different chain.
func TestSubsidyMilestones(t *testing.T) {
	cases := []struct {
		height int32
		pebbles int64
	}{
		// The paper prints these to six decimals; these are the pebbles
		// they round from.
		{0, 50 * 1e8},
		{210_000, 3_032_653_299},
		{420_000, 1_839_397_206},
	}
	for _, c := range cases {
		if got := cairnSubsidy(c.height); got != c.pebbles {
			t.Fatalf("subsidy at %d: got %d, paper says %d", c.height, got, c.pebbles)
		}
	}
}
