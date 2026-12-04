// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package merkle

import (
	"bytes"
	"fmt"
	"testing"
)

func leaves(n int) [][]byte {
	out := make([][]byte, n)
	for i := range out {
		out[i] = LeafHash([]byte(fmt.Sprintf("item-%d", i)))
	}
	return out
}

// TestMerkleProofRoundTrip checks that every leaf's proof folds back to the root
// for tree sizes that include the odd-node promotion path.
func TestMerkleProofRoundTrip(t *testing.T) {
	for _, n := range []int{1, 2, 3, 4, 5, 7, 8, 9} {
		ls := leaves(n)
		root := Root(ls)
		for i := range ls {
			proof, err := Proof(ls, i)
			if err != nil {
				t.Fatalf("n=%d index=%d: %v", n, i, err)
			}
			got := Fold(ls[i], i, proof)
			if !bytes.Equal(got, root) {
				t.Fatalf("n=%d index=%d: proof folded to %x, want %x", n, i, got, root)
			}
		}
	}
}

// TestMerkleTamperedLeafFails is the property the tool sells: change one byte of
// one file and its proof no longer reaches the root.
func TestMerkleTamperedLeafFails(t *testing.T) {
	ls := leaves(5)
	root := Root(ls)
	proof, err := Proof(ls, 2)
	if err != nil {
		t.Fatal(err)
	}
	tampered := LeafHash([]byte("item-2 "))
	got := Fold(tampered, 2, proof)
	if bytes.Equal(got, root) {
		t.Fatal("tampered leaf still folded to the root")
	}
}

// TestMerkleRootIsOrderSensitive guards against a root that ignores ordering,
// which would let someone reorder a batch without detection.
func TestMerkleRootIsOrderSensitive(t *testing.T) {
	ls := leaves(4)
	swapped := [][]byte{ls[1], ls[0], ls[3], ls[2]}
	if bytes.Equal(Root(ls), Root(swapped)) {
		t.Fatal("root did not change when the batch order changed")
	}
}

// TestLeafHashDiffersOnOneByte pins the leaf function itself.
func TestLeafHashDiffersOnOneByte(t *testing.T) {
	a := LeafHash([]byte("hello"))
	b := LeafHash([]byte("hellp"))
	if bytes.Equal(a, b) {
		t.Fatal("one byte change produced the same leaf hash")
	}
	if len(a) != 32 {
		t.Fatalf("leaf hash is %d bytes, want 32", len(a))
	}
}
