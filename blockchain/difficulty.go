// Copyright (c) 2013-2017 The btcsuite developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package blockchain

import (
	"math/big"
	"time"

	"github.com/btcsuite/btcd/blockchain/internal/workmath"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/chainhash/v2"
)

// HashToBig converts a chainhash.Hash into a big.Int that can be used to
// perform math comparisons.
func HashToBig(hash *chainhash.Hash) *big.Int {
	return workmath.HashToBig(hash)
}

// CompactToBig converts a compact representation of a whole number N to an
// unsigned 32-bit number.  The representation is similar to IEEE754 floating
// point numbers.
//
// Like IEEE754 floating point, there are three basic components: the sign,
// the exponent, and the mantissa.  They are broken out as follows:
//
// - the most significant 8 bits represent the unsigned base 256 exponent
// - bit 23 (the 24th bit) represents the sign bit
// - the least significant 23 bits represent the mantissa
//
//	-------------------------------------------------
//	|   Exponent     |    Sign    |    Mantissa     |
//	-------------------------------------------------
//	| 8 bits [31-24] | 1 bit [23] | 23 bits [22-00] |
//	-------------------------------------------------
//
// The formula to calculate N is:
//
//	N = (-1^sign) * mantissa * 256^(exponent-3)
//
// This compact form is only used in bitcoin to encode unsigned 256-bit numbers
// which represent difficulty targets, thus there really is not a need for a
// sign bit, but it is implemented here to stay consistent with bitcoind.
func CompactToBig(compact uint32) *big.Int {
	return workmath.CompactToBig(compact)
}

// BigToCompact converts a whole number N to a compact representation using
// an unsigned 32-bit number.  The compact representation only provides 23 bits
// of precision, so values larger than (2^23 - 1) only encode the most
// significant digits of the number.  See CompactToBig for details.
func BigToCompact(n *big.Int) uint32 {
	return workmath.BigToCompact(n)
}

// CalcWork calculates a work value from difficulty bits.  Bitcoin increases
// the difficulty for generating a block by decreasing the value which the
// generated hash must be less than.  This difficulty target is stored in each
// block header using a compact representation as described in the documentation
// for CompactToBig.  The main chain is selected by choosing the chain that has
// the most proof of work (highest difficulty).  Since a lower target difficulty
// value equates to higher actual difficulty, the work value which will be
// accumulated must be the inverse of the difficulty.  Also, in order to avoid
// potential division by zero and really small floating point numbers, the
// result adds 1 to the denominator and multiplies the numerator by 2^256.
func CalcWork(bits uint32) *big.Int {
	return workmath.CalcWork(bits)
}

// calcEasiestDifficulty calculates the easiest possible difficulty that a block
// can have given starting difficulty bits and a duration.  It is mainly used to
// verify that claimed proof of work by a block is sane as compared to a
// known good checkpoint.
func (b *BlockChain) calcEasiestDifficulty(bits uint32, duration time.Duration) uint32 {
	// Convert types used in the calculations below.
	durationVal := int64(duration / time.Second)
	adjustmentFactor := big.NewInt(b.chainParams.RetargetAdjustmentFactor)

	// The test network rules allow minimum difficulty blocks after more
	// than twice the desired amount of time needed to generate a block has
	// elapsed.
	if b.chainParams.ReduceMinDifficulty {
		reductionTime := int64(b.chainParams.MinDiffReductionTime /
			time.Second)
		if durationVal > reductionTime {
			return b.chainParams.PowLimitBits
		}
	}

	// Since easier difficulty equates to higher numbers, the easiest
	// difficulty for a given duration is the largest value possible given
	// the number of retargets for the duration and starting difficulty
	// multiplied by the max adjustment factor.
	newTarget := CompactToBig(bits)
	for durationVal > 0 && newTarget.Cmp(b.chainParams.PowLimit) < 0 {
		newTarget.Mul(newTarget, adjustmentFactor)
		durationVal -= b.maxRetargetTimespan
	}

	// Limit new value to the proof of work limit.
	if newTarget.Cmp(b.chainParams.PowLimit) > 0 {
		newTarget.Set(b.chainParams.PowLimit)
	}

	return BigToCompact(newTarget)
}

// findPrevTestNetDifficulty returns the difficulty of the previous block which
// did not have the special testnet minimum difficulty rule applied.
func findPrevTestNetDifficulty(startNode HeaderCtx, c ChainCtx) uint32 {
	// Search backwards through the chain for the last block without
	// the special rule applied.
	iterNode := startNode
	for iterNode != nil && iterNode.Height()%c.BlocksPerRetarget() != 0 &&
		iterNode.Bits() == c.ChainParams().PowLimitBits {

		iterNode = iterNode.Parent()
	}

	// Return the found difficulty or the minimum difficulty if no
	// appropriate block was found.
	lastBits := c.ChainParams().PowLimitBits
	if iterNode != nil {
		lastBits = iterNode.Bits()
	}
	return lastBits
}

// calcNextRequiredDifficulty calculates the required difficulty for the block
// after the passed previous HeaderCtx based on the difficulty retarget rules.
// This function differs from the exported CalcNextRequiredDifficulty in that
// the exported version uses the current best chain as the previous HeaderCtx
// while this function accepts any block node. This function accepts a ChainCtx
// parameter that gives the necessary difficulty context variables.
func calcNextRequiredDifficulty(lastNode HeaderCtx, newBlockTime time.Time,
	c ChainCtx) (uint32, error) {

	// Cairn retargets on every block instead of once per difficulty period.
	if c.ChainParams().CairnRules {
		return cairnNextRequiredDifficulty(lastNode, newBlockTime, c)
	}

	// Emulate the same behavior as Bitcoin Core that for regtest there is
	// no difficulty retargeting.
	if c.ChainParams().PoWNoRetargeting {
		return c.ChainParams().PowLimitBits, nil
	}

	// Genesis block.
	if lastNode == nil {
		return c.ChainParams().PowLimitBits, nil
	}

	// Return the previous block's difficulty requirements if this block
	// is not at a difficulty retarget interval.
	if (lastNode.Height()+1)%c.BlocksPerRetarget() != 0 {
		// For networks that support it, allow special reduction of the
		// required difficulty once too much time has elapsed without
		// mining a block.
		if c.ChainParams().ReduceMinDifficulty {
			// Return minimum difficulty when more than the desired
			// amount of time has elapsed without mining a block.
			reductionTime := int64(c.ChainParams().MinDiffReductionTime /
				time.Second)
			allowMinTime := lastNode.Timestamp() + reductionTime
			if newBlockTime.Unix() > allowMinTime {
				return c.ChainParams().PowLimitBits, nil
			}

			// The block was mined within the desired timeframe, so
			// return the difficulty for the last block which did
			// not have the special minimum difficulty rule applied.
			return findPrevTestNetDifficulty(lastNode, c), nil
		}

		// For the main network (or any unrecognized networks), simply
		// return the previous block's difficulty requirements.
		return lastNode.Bits(), nil
	}

	// Get the block node at the previous retarget (targetTimespan days
	// worth of blocks).
	firstNode := lastNode.RelativeAncestorCtx(c.BlocksPerRetarget() - 1)
	if firstNode == nil {
		return 0, AssertError("unable to obtain previous retarget block")
	}

	// Limit the amount of adjustment that can occur to the previous
	// difficulty.
	actualTimespan := lastNode.Timestamp() - firstNode.Timestamp()
	adjustedTimespan := actualTimespan
	if actualTimespan < c.MinRetargetTimespan() {
		adjustedTimespan = c.MinRetargetTimespan()
	} else if actualTimespan > c.MaxRetargetTimespan() {
		adjustedTimespan = c.MaxRetargetTimespan()
	}

	// Special difficulty rule for Testnet4
	oldTarget := CompactToBig(lastNode.Bits())
	if c.ChainParams().EnforceBIP94 {
		// Here we use the first block of the difficulty period. This way
		// the real difficulty is always preserved in the first block as
		// it is not allowed to use the min-difficulty exception.
		oldTarget = CompactToBig(firstNode.Bits())
	}

	// Calculate new target difficulty as:
	//  currentDifficulty * (adjustedTimespan / targetTimespan)
	// The result uses integer division which means it will be slightly
	// rounded down.  Bitcoind also uses integer division to calculate this
	// result.
	newTarget := new(big.Int).Mul(oldTarget, big.NewInt(adjustedTimespan))
	targetTimeSpan := int64(c.ChainParams().TargetTimespan / time.Second)
	newTarget.Div(newTarget, big.NewInt(targetTimeSpan))

	// Limit new value to the proof of work limit.
	if newTarget.Cmp(c.ChainParams().PowLimit) > 0 {
		newTarget.Set(c.ChainParams().PowLimit)
	}

	// Log new target difficulty and return it.  The new target logging is
	// intentionally converting the bits back to a number instead of using
	// newTarget since conversion to the compact representation loses
	// precision.
	newTargetBits := BigToCompact(newTarget)
	log.Debugf("Difficulty retarget at block height %d", lastNode.Height()+1)
	log.Debugf("Old target %08x (%064x)", lastNode.Bits(), oldTarget)
	log.Debugf("New target %08x (%064x)", newTargetBits, CompactToBig(newTargetBits))
	log.Debugf("Actual timespan %v, adjusted timespan %v, target timespan %v",
		time.Duration(actualTimespan)*time.Second,
		time.Duration(adjustedTimespan)*time.Second,
		c.ChainParams().TargetTimespan)

	return newTargetBits, nil
}

// CalcNextRequiredDifficulty calculates the required difficulty for the block
// after the end of the current best chain based on the difficulty retarget
// rules.
//
// This function is safe for concurrent access.
// cairnDifficultyWindow is the number of block intervals Cairn averages over.
// 90 blocks is the usual LWMA window: long enough to smooth noise, short enough
// to react to a hashrate change within a couple of hours.
const cairnDifficultyWindow = 90

// cairnNextRequiredDifficulty returns the difficulty for the next block using a
// linearly weighted moving average of recent solve times (LWMA-1).
//
// A periodic retarget is unusable on a new chain: a sudden order of magnitude
// hashrate change is only corrected after a full difficulty period, and until
// then blocks arrive far too fast. Since Cairn indexes issuance by block
// height, fast blocks would also mean fast inflation, so difficulty has to
// track hashrate on every block.
//
// Solve times are clamped to [target/4, 6*target] so one outlier (or a miner
// lying about timestamps) cannot move difficulty further than the weighting
// allows, and the resulting target is clamped to the proof of work limit.
func cairnNextRequiredDifficulty(lastNode HeaderCtx, newBlockTime time.Time,
	c ChainCtx) (uint32, error) {
	params := c.ChainParams()
	if lastNode == nil {
		return params.PowLimitBits, nil
	}

	targetSpacing := int64(params.TargetTimePerBlock / time.Second)
	if targetSpacing <= 0 {
		targetSpacing = 600
	}

	// Emergency floor. A difficulty spike (or a bad timestamp) can leave a
	// small chain unable to produce the next block, and with per-block
	// retargeting there is no rule that would ever let it recover quickly.
	// Like Bitcoin testnet, drop to the easiest allowed target when the chain
	// has been stalled for too long, so it can always restart.
	if params.ReduceMinDifficulty {
		stalled := newBlockTime.Unix() - lastNode.Timestamp()
		if stalled > int64(params.MinDiffReductionTime/time.Second) {
			return params.PowLimitBits, nil
		}
	}

	// From CairnStallHeight on, the emergency floor above is no longer a
	// test-network rule only: a chain that has sat quiet for CairnStallTime
	// may mine its next block at the minimum difficulty, whatever the LWMA
	// window would ask for. See chaincfg.CairnStallHeight for why.
	if params.CairnRules && lastNode.Height()+1 >= chaincfg.CairnStallHeight {
		stalled := newBlockTime.Unix() - lastNode.Timestamp()
		if stalled > int64(chaincfg.CairnStallTime/time.Second) {
			return params.PowLimitBits, nil
		}
	}

	// Walk backwards over the window, collecting timestamps and targets.
	//
	// The base target is the mean of the window, not the newest header's
	// target. Using the newest target while the solve times come from the
	// whole window makes the update a positive feedback loop during a
	// transition: difficulty falls, but the window still reports long solve
	// times from the old difficulty, so the next update multiplies a target
	// that is already too low by a ratio that is too large, and the error
	// reverses instead of settling. A simulation of the two variants puts the
	// newest-target rule at several hundred percent stationary deviation and
	// the window mean near the 12% the estimator implies.
	timestamps := make([]int64, 0, cairnDifficultyWindow+1)
	newestBits := lastNode.Bits()
	targetSum := new(big.Int)
	windowTargets := 0
	resetAtStall := params.CairnRules &&
		lastNode.Height()+1 >= chaincfg.CairnStallResetHeight
	for n := lastNode; n != nil && len(timestamps) < cairnDifficultyWindow+1; n = n.Parent() {
		timestamps = append(timestamps, n.Timestamp())
		targetSum.Add(targetSum, CompactToBig(n.Bits()))
		windowTargets++

		// A block that arrived after a stall starts a fresh window: the spike
		// that made the chain stall is history by then, and averaging it back
		// in would ask the block after a stall to be as hard as the one nobody
		// could find. See chaincfg.CairnStallResetHeight.
		if resetAtStall && n.Parent() != nil &&
			n.Timestamp()-n.Parent().Timestamp() > int64(chaincfg.CairnStallTime/time.Second) {
			break
		}
	}
	if len(timestamps) < 2 {
		return newestBits, nil
	}

	// timestamps[0] is the tip, so interval i is timestamps[i]-timestamps[i+1]
	// and interval 0 is the most recent one. LWMA weights recent intervals
	// highest, which is what makes it react quickly to a hashrate change
	// instead of averaging in stale history.
	intervals := len(timestamps) - 1
	var weightedSum, weightSum int64
	for i := 0; i < intervals; i++ {
		solve := timestamps[i] - timestamps[i+1]
		// Timestamps have one-second granularity, so a sub-second interval
		// reads as zero. Clamping into [target/4, 6*target] both handles that
		// and bounds how far a single interval can move difficulty: without the
		// lower bound, instant blocks would tighten the target by the full
		// ratio every block and overshoot the equilibrium by orders of
		// magnitude before the chain had a chance to slow down.
		minSolve := targetSpacing / 4
		if minSolve < 1 {
			minSolve = 1
		}
		if solve < minSolve {
			solve = minSolve
		}
		if maxSolve := 6 * targetSpacing; solve > maxSolve {
			solve = maxSolve
		}
		w := int64(intervals - i) // newest interval gets the largest weight
		weightedSum += solve * w
		weightSum += w
	}

	baseTarget := new(big.Int).Div(targetSum, big.NewInt(int64(windowTargets)))
	if baseTarget.Sign() <= 0 {
		return newestBits, nil
	}
	return cairnLWMABits(weightedSum, weightSum, targetSpacing,
		BigToCompact(baseTarget), newestBits, params), nil
}

// cairnLWMABits is the pure part of the retarget: it takes the weighted sum of
// solve times, the sum of weights and the target spacing, and returns the next
// block's compact difficulty.
//
// newTarget = oldTarget * weightedSum / (weightSum * targetSpacing), evaluated
// in integers so every node computes bit-identical results.
func cairnLWMABits(weightedSum, weightSum, targetSpacing int64, baseBits,
	newestBits uint32, params *chaincfg.Params) uint32 {

	if weightSum <= 0 || targetSpacing <= 0 {
		return newestBits
	}

	baseTarget := CompactToBig(baseBits)
	oldTarget := CompactToBig(newestBits)
	newTarget := new(big.Int).Mul(baseTarget, big.NewInt(weightedSum))
	newTarget.Div(newTarget, big.NewInt(weightSum*targetSpacing))

	// Bound the move to a factor of two per block. A chain that starts at the
	// easiest difficulty while the real hashrate is orders of magnitude higher
	// would otherwise tighten by the full ratio on every block and overshoot
	// its equilibrium long before any block had time to slow down. Two per
	// block still adapts by 1000x in ten blocks, which is enough for a hashrate
	// shock, without ever jumping past the target.
	lower := new(big.Int).Div(oldTarget, big.NewInt(2))
	upper := new(big.Int).Mul(oldTarget, big.NewInt(2))
	if newTarget.Cmp(upper) > 0 {
		newTarget = upper
	}
	if newTarget.Cmp(lower) < 0 {
		newTarget = lower
	}

	if newTarget.Sign() <= 0 {
		newTarget.SetInt64(1)
	}
	if newTarget.Cmp(params.PowLimit) > 0 {
		newTarget.Set(params.PowLimit)
	}

	return BigToCompact(newTarget)
}

func (b *BlockChain) CalcNextRequiredDifficulty(timestamp time.Time) (uint32, error) {
	b.chainLock.Lock()
	difficulty, err := calcNextRequiredDifficulty(b.bestChain.Tip(), timestamp, b)
	b.chainLock.Unlock()
	return difficulty, err
}
