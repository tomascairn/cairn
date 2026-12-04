// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/btcsuite/btcd/cmd/internal/merkle"
)

// forgedReceipt is the shape of a receipt built offline, with no node involved.
//
// It exists because the same receipt used to be assembled with a shell loop:
// hashes were concatenated with string interpolation, and a run that produced a
// syntactically valid receipt with no payload passed every check the shell made.
// Here the payload is the file's own bytes and the proof is folded back to the
// root before the file is written, so a receipt that cannot be verified is never
// produced.
type forgedReceipt struct {
	Version     int          `json:"version"`
	LeafCount   int          `json:"leaf_count"`
	MerkleRoot  string       `json:"merkle_root"`
	Files       []forgedFile `json:"files"`
	CreatedUnix int64        `json:"created_unix"`
}

type forgedFile struct {
	Name   string   `json:"name"`
	SHA256 string   `json:"sha256"` // what sha256sum prints for the file
	Leaf   string   `json:"leaf"`   // the tree's leaf: double SHA-256 of the file
	Index  int      `json:"index"`
	Proof  []string `json:"proof"` // hex sibling hashes, "" for a promoted node
}

func cmdForgeReceipt(args []string) {
	fs := flag.NewFlagSet("forge-receipt", flag.ExitOnError)
	outPath := fs.String("out", "receipt.json", "where to write the receipt")
	fs.Parse(args)

	receipt, err := buildReceipt(fs.Args())
	if err != nil {
		fatal(err)
	}

	blob, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		fatal(err)
	}
	blob = append(blob, '\n')
	if err := os.WriteFile(*outPath, blob, 0o644); err != nil {
		fatal(err)
	}

	fmt.Printf("%d file(s), root %s\nwrote %s\n",
		len(receipt.Files), receipt.MerkleRoot, *outPath)
}

// buildReceipt reduces files to a root and the proof for each one. It refuses to
// return a receipt whose proofs do not fold, so the caller never writes one.
func buildReceipt(paths []string) (forgedReceipt, error) {
	if len(paths) == 0 {
		return forgedReceipt{}, fmt.Errorf("forge-receipt needs at least one file")
	}

	leaves := make([][]byte, len(paths))
	plain := make([]string, len(paths))
	for i, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return forgedReceipt{}, err
		}
		// Both hashes are recorded: the single one is what a reader can check
		// with sha256sum, the doubled one is the tree's leaf. A receipt that
		// stored only the leaf under the name "sha256" would look wrong to
		// anyone who compared it with the tool they already trust.
		sum := sha256.Sum256(data)
		plain[i] = hex.EncodeToString(sum[:])
		leaves[i] = merkle.LeafHash(data)
	}

	root := merkle.Root(leaves)
	receipt := forgedReceipt{
		Version:     1,
		LeafCount:   len(leaves),
		MerkleRoot:  hex.EncodeToString(root),
		CreatedUnix: time.Now().Unix(),
	}

	for i, path := range paths {
		proof, err := merkle.Proof(leaves, i)
		if err != nil {
			return forgedReceipt{}, err
		}
		encoded := make([]string, len(proof))
		for j, sibling := range proof {
			if sibling != nil {
				encoded[j] = hex.EncodeToString(sibling)
			}
		}

		// Fold before writing anything: a receipt is only a receipt if it walks
		// back to the root it names.
		if got := merkle.Fold(leaves[i], i, proof); hex.EncodeToString(got) != receipt.MerkleRoot {
			return forgedReceipt{}, fmt.Errorf("%s: proof does not fold back to the root", path)
		}

		receipt.Files = append(receipt.Files, forgedFile{
			Name:   path,
			SHA256: plain[i],
			Leaf:   hex.EncodeToString(leaves[i]),
			Index:  i,
			Proof:  encoded,
		})
	}
	return receipt, nil
}
