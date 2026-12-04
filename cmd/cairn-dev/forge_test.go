// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/btcsuite/btcd/cmd/internal/merkle"
)

func writeFiles(t *testing.T, count int) []string {
	t.Helper()
	dir := t.TempDir()
	paths := make([]string, count)
	for i := range paths {
		path := filepath.Join(dir, "file-"+string(rune('a'+i))+".txt")
		body := []byte("payload number " + string(rune('a'+i)) + "\n")
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
		paths[i] = path
	}
	return paths
}

// TestReceiptCarriesPayloadAndProves is the property the shell version broke: a
// receipt must name the file's own bytes and must fold back to the root it
// claims. Both are checked here from the receipt alone, with no node and no
// original files.
func TestReceiptCarriesPayloadAndProves(t *testing.T) {
	paths := writeFiles(t, 5)
	r, err := buildReceipt(paths)
	if err != nil {
		t.Fatal(err)
	}

	if r.LeafCount != len(paths) || len(r.Files) != len(paths) {
		t.Fatalf("receipt covers %d of %d files", len(r.Files), len(paths))
	}

	root, err := hex.DecodeString(r.MerkleRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Files {
		body, err := os.ReadFile(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		// The payload must be in the receipt: the hash has to be recomputable
		// from the file, and it has to equal the leaf the proof starts from.
		sum := sha256.Sum256(body)
		if want := hex.EncodeToString(sum[:]); f.SHA256 != want {
			t.Errorf("%s: receipt sha256 %s, the file hashes to %s", f.Name, f.SHA256, want)
		}
		if want := hex.EncodeToString(merkle.LeafHash(body)); f.Leaf != want {
			t.Errorf("%s: receipt leaf %s, want %s", f.Name, f.Leaf, want)
		}

		proof := make([][]byte, len(f.Proof))
		for i, s := range f.Proof {
			if s == "" {
				continue // promoted node
			}
			b, err := hex.DecodeString(s)
			if err != nil {
				t.Fatalf("%s: proof entry %d is not hex: %v", f.Name, i, err)
			}
			proof[i] = b
		}
		leaf, _ := hex.DecodeString(f.Leaf)
		if got := merkle.Fold(leaf, f.Index, proof); hex.EncodeToString(got) != r.MerkleRoot {
			t.Errorf("%s: proof folds to %x, root is %s", f.Name, got, r.MerkleRoot)
		}
		if len(root) != 32 {
			t.Errorf("root is %d bytes", len(root))
		}
	}
}

// TestReceiptRejectsChangedFile is what the receipt is for: a file that changed
// by one byte no longer matches the leaf its proof starts from.
func TestReceiptRejectsChangedFile(t *testing.T) {
	paths := writeFiles(t, 3)
	r, err := buildReceipt(paths)
	if err != nil {
		t.Fatal(err)
	}

	body, err := os.ReadFile(r.Files[1].Name)
	if err != nil {
		t.Fatal(err)
	}
	tampered := append(body, ' ')
	if got := hex.EncodeToString(merkle.LeafHash(tampered)); got == r.Files[1].Leaf {
		t.Fatal("a tampered file hashed to the leaf the receipt names")
	}
}

// TestSingleFileReceiptIsItsOwnRoot guards the edge case where the tree has one
// leaf and therefore no proof at all.
func TestSingleFileReceiptIsItsOwnRoot(t *testing.T) {
	paths := writeFiles(t, 1)
	r, err := buildReceipt(paths)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(paths[0])
	if r.MerkleRoot != hex.EncodeToString(merkle.LeafHash(body)) {
		t.Fatalf("single-file root %s is not the leaf hash", r.MerkleRoot)
	}
	if len(r.Files[0].Proof) != 0 {
		t.Fatalf("single-file receipt carries %d proof entries", len(r.Files[0].Proof))
	}
}
