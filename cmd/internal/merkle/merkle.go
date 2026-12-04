// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// Package merkle builds the trees behind a commitment receipt: file hashes
// reduced to one root, and the sibling paths that let a reader walk a single
// file back to it. It is shared by the tools rather than copied into each,
// because two implementations of a proof format is how receipts stop verifying.
package merkle

import (
	"crypto/sha256"
	"fmt"
)

// LeafHash is the hash of a single anchored item.
//
// Double SHA-256 is used so the tree has the same shape as the chain's own
// Merkle trees and avoids the length-extension property of a single pass.
func LeafHash(data []byte) []byte {
	first := sha256.Sum256(data)
	second := sha256.Sum256(first[:])
	return second[:]
}

// hashPair hashes two child nodes.
func hashPair(left, right []byte) []byte {
	buf := make([]byte, 0, len(left)+len(right))
	buf = append(buf, left...)
	buf = append(buf, right...)
	h := sha256.Sum256(buf)
	h2 := sha256.Sum256(h[:])
	return h2[:]
}

// Root reduces the leaves to a single root.
//
// An odd node at any level is promoted unchanged to the next level, which is the
// same rule Bitcoin uses for transaction trees. With a single leaf the root is
// the leaf itself.
func Root(leaves [][]byte) []byte {
	if len(leaves) == 0 {
		return nil
	}
	level := make([][]byte, len(leaves))
	copy(level, leaves)
	for len(level) > 1 {
		next := make([][]byte, 0, (len(level)+1)/2)
		for i := 0; i < len(level); i += 2 {
			if i+1 == len(level) {
				next = append(next, level[i])
				continue
			}
			next = append(next, hashPair(level[i], level[i+1]))
		}
		level = next
	}
	return level[0]
}

// Proof returns the sibling hashes needed to walk from the leaf at index
// up to the root, together with the index itself so the direction at each level
// is unambiguous.
func Proof(leaves [][]byte, index int) ([][]byte, error) {
	if index < 0 || index >= len(leaves) {
		return nil, fmt.Errorf("leaf index %d out of range", index)
	}
	if len(leaves) == 1 {
		return nil, nil
	}

	level := make([][]byte, len(leaves))
	copy(level, leaves)

	var proof [][]byte
	idx := index
	for len(level) > 1 {
		// Sibling of idx at this level, if it exists.
		var sibling []byte
		if idx%2 == 0 {
			if idx+1 < len(level) {
				sibling = level[idx+1]
			}
		} else {
			sibling = level[idx-1]
		}
		if sibling == nil {
			// Odd node promoted without hashing: no sibling, the caller must
			// treat the level as a pass-through. Encoding this as a nil entry
			// keeps the proof the same length as the tree height.
			proof = append(proof, nil)
		} else {
			proof = append(proof, sibling)
		}

		next := make([][]byte, 0, (len(level)+1)/2)
		for i := 0; i < len(level); i += 2 {
			if i+1 == len(level) {
				next = append(next, level[i])
				continue
			}
			next = append(next, hashPair(level[i], level[i+1]))
		}
		level = next
		idx /= 2
	}
	return proof, nil
}

// Fold recomputes the root from a leaf, its index and the sibling path.
func Fold(leaf []byte, index int, proof [][]byte) []byte {
	cur := leaf
	idx := index
	for _, sibling := range proof {
		if sibling == nil {
			// Promoted node: hash unchanged.
			idx /= 2
			continue
		}
		if idx%2 == 0 {
			cur = hashPair(cur, sibling)
		} else {
			cur = hashPair(sibling, cur)
		}
		idx /= 2
	}
	return cur
}
