#!/usr/bin/env python3
"""Independent Python reference for Cairn's difficulty rule.

This file is not used by the chain. It exists so the Go implementation has a
second implementation to be checked against: the same solve-time sequence is
replayed here and in blockchain/cairn_lwma_reference_test.go, and the two must
produce the same bits for every block. If a future edit changes one side and not
the other, the test fails.

The rule (LWMA-1, window 90) is implemented from the paper and the code, not
imported from Go: compact target encoding, the clamped solve times, the linear
weighting, and the integer target update are all re-derived here.
"""

import sys

# Solve times for the replay, in seconds, cycled by block index. Values are
# chosen to exercise every clamp: min_solve = max(spacing//4, 1) = 2, and
# max_solve = 6*spacing = 60. They must stay identical to the array in
# cairn_lwma_reference_test.go.
SOLVES = [1, 3, 10, 30, 61, 120, 0, 10]

# The development network, which keeps the replay short: 10s spacing and the
# easy proof-of-work limit.
#
# PowLimit (the "never easier than this" cap) and PowLimitBits (the compact
# target) are separate fields that do not round-trip: simNetPowLimit is 2^255-1,
# while the compact bits 0x207fffff decode to a value a little below it. The cap
# is the exact integer, exactly as chaincfg stores it.
SPACING = 10
POW_LIMIT_BITS = 0x207FFFFF
POW_LIMIT = (1 << 255) - 1
WINDOW = 90
BLOCKS = 300

# CairnTestParams keeps the emergency floor: a block that arrives more than one
# minute after the tip gets the easiest allowed target, so a stalled local chain
# can always restart. The solve times include 61s and 120s to exercise it.
REDUCE_MIN_DIFFICULTY = True
MIN_DIFF_REDUCTION = 60


def compact_to_big(compact: int) -> int:
    """Mirror of workmath.CompactToBig."""
    mantissa = compact & 0x007FFFFF
    negative = (compact & 0x00800000) != 0
    exponent = compact >> 24
    if exponent <= 3:
        mantissa >>= 8 * (3 - exponent)
        bn = mantissa
    else:
        bn = mantissa << (8 * (exponent - 3))
    return -bn if negative else bn


def big_to_compact(n: int) -> int:
    """Mirror of workmath.BigToCompact."""
    if n == 0:
        return 0
    # exponent is the byte length of the number, exactly len(n.Bytes()).
    exponent = (n.bit_length() + 7) // 8
    if exponent <= 3:
        mantissa = (n & 0xFFFFFFFF) << (8 * (3 - exponent))
    else:
        mantissa = (n >> (8 * (exponent - 3))) & 0xFFFFFFFF
    mantissa &= 0xFFFFFFFF
    if mantissa & 0x00800000:
        mantissa >>= 8
        exponent += 1
    compact = (exponent << 24) | mantissa
    if n < 0:
        compact |= 0x00800000
    return compact


def lwma_bits(weighted_sum, weight_sum, base_bits, newest_bits, pow_limit):
    """Mirror of cairnLWMABits."""
    if weight_sum <= 0:
        return newest_bits
    base = compact_to_big(base_bits)
    old = compact_to_big(newest_bits)
    new = base * weighted_sum // (weight_sum * SPACING)

    lower = old // 2
    upper = old * 2
    if new > upper:
        new = upper
    if new < lower:
        new = lower
    if new <= 0:
        new = 1
    if new > pow_limit:
        new = pow_limit
    return big_to_compact(new)


def next_bits(timestamps, bits):
    """One retarget step. `timestamps` and `bits` are newest-first and the same
    length; both carry at most WINDOW+1 entries, the oldest dropped."""
    if len(timestamps) < 2:
        return bits[0]

    newest_bits = bits[0]
    base_exact = sum(compact_to_big(b) for b in bits) // len(bits)
    if base_exact <= 0:
        return newest_bits

    intervals = len(timestamps) - 1
    weighted = 0
    weight = 0
    min_solve = max(SPACING // 4, 1)
    max_solve = 6 * SPACING
    for i in range(intervals):
        solve = timestamps[i] - timestamps[i + 1]
        if solve < min_solve:
            solve = min_solve
        if solve > max_solve:
            solve = max_solve
        w = intervals - i
        weighted += solve * w
        weight += w

    return lwma_bits(weighted, weight, big_to_compact(base_exact), newest_bits,
                     POW_LIMIT)


def replay():
    """Replay the fixed solve sequence from genesis, returning height -> bits."""

    # timestamps[0] and bits[0] are the tip (newest). Genesis is block 0.
    ts = 1_700_000_000
    timestamps = [ts]
    bits = [POW_LIMIT_BITS]

    out = {0: POW_LIMIT_BITS}
    for height in range(1, BLOCKS + 1):
        solve = SOLVES[(height - 1) % len(SOLVES)]
        ts += solve
        # The emergency floor, mirroring cairnNextRequiredDifficulty: a stall
        # longer than the reduction time resets to the easiest target.
        if REDUCE_MIN_DIFFICULTY and solve > MIN_DIFF_REDUCTION:
            nxt = POW_LIMIT_BITS
        else:
            nxt = next_bits(timestamps, bits)
        timestamps.insert(0, ts)
        bits.insert(0, nxt)
        if len(timestamps) > WINDOW + 1:
            timestamps.pop()
            bits.pop()
        out[height] = nxt
    return out


def main():
    for height, bits in sorted(replay().items()):
        print(f"{height} {bits:08x}")


if __name__ == "__main__":
    sys.exit(main())
