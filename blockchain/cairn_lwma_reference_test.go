// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package blockchain

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/btcsuite/btcd/chaincfg/v2"
)

// cairnLWMAWindow and the solve pattern below must match scripts/lwma_reference.py.

// lwmaSolvePattern is the solve-time sequence, in seconds, replayed by both this
// test and the Python reference. Values exercise every clamp.
var lwmaSolvePattern = []int64{1, 3, 10, 30, 61, 120, 0, 10}

// lwmaNode is the smallest HeaderCtx: a timestamp, a compact target and a parent.
type lwmaNode struct {
	ts     int64
	bits   uint32
	height int32
	parent *lwmaNode
}

func (n *lwmaNode) Height() int32    { return n.height }
func (n *lwmaNode) Bits() uint32     { return n.bits }
func (n *lwmaNode) Timestamp() int64 { return n.ts }
func (n *lwmaNode) Parent() HeaderCtx {
	if n.parent == nil {
		return nil
	}
	return n.parent
}
func (n *lwmaNode) RelativeAncestorCtx(distance int32) HeaderCtx {
	cur := n
	for i := int32(0); i < distance && cur != nil; i++ {
		cur = cur.parent
	}
	return cur
}

// TestCairnLWMAMatchesPythonReference replays the same solve-time sequence as
// scripts/lwma_reference.py through the real retarget function and checks the
// resulting bits against the Python file, block by block. The two are written in
// different languages from the same description; agreement is the check that
// neither has an off-by-one, a wrong clamp or a wrong compact encoding.
func TestCairnLWMAMatchesPythonReference(t *testing.T) {
	params := &chaincfg.CairnTestParams
	ctx := stubChainCtx{params: params}

	const start = int64(1_700_000_000)
	const blocks = 300

	genesis := &lwmaNode{ts: start, bits: params.PowLimitBits, height: 0}
	tip := genesis
	ts := start

	got := map[int32]uint32{0: params.PowLimitBits}
	for height := int32(1); height <= blocks; height++ {
		solve := lwmaSolvePattern[(height-1)%int32(len(lwmaSolvePattern))]
		ts += solve
		bits, err := cairnNextRequiredDifficulty(tip, time.Unix(ts, 0), ctx)
		if err != nil {
			t.Fatalf("height %d: %v", height, err)
		}
		tip = &lwmaNode{ts: ts, bits: bits, height: height, parent: tip}
		got[height] = bits
	}

	want := readReferenceBits(t)
	for h := int32(0); h <= blocks; h++ {
		w, ok := want[h]
		if !ok {
			t.Fatalf("reference has no entry for height %d", h)
		}
		if got[h] != w {
			t.Errorf("height %d: Go computes %08x, Python reference says %08x",
				h, got[h], w)
		}
	}
}

// readReferenceBits loads scripts/lwma_expected.txt, one "height bits" per line.
func readReferenceBits(t *testing.T) map[int32]uint32 {
	t.Helper()
	path := "../scripts/lwma_expected.txt"
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v (run scripts/lwma_reference.py to regenerate it)", path, err)
	}
	defer f.Close()

	out := map[int32]uint32{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("bad line in reference: %q", line)
		}
		height, err := strconv.ParseInt(fields[0], 10, 32)
		if err != nil {
			t.Fatalf("bad height %q: %v", fields[0], err)
		}
		bits, err := strconv.ParseUint(fields[1], 16, 32)
		if err != nil {
			t.Fatalf("bad bits %q: %v", fields[1], err)
		}
		out[int32(height)] = uint32(bits)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
