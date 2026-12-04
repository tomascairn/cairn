// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"strconv"
	"strings"

	"github.com/btcsuite/btcd/blockchain"
	"github.com/btcsuite/btcd/btcutil/v2"
	"github.com/btcsuite/btcd/chainhash/v2"
	"github.com/btcsuite/btcd/cmd/internal/cairnwallet"
	"github.com/btcsuite/btcd/wire/v2"
)

// sizeKey is the fixed seed sizes derives its keys from. A fixed seed makes the
// table reproducible: the same command prints the same bytes on any machine.
func sizeKey(index uint32) (*cairnwallet.Key, error) {
	seed := sha256.Sum256([]byte("cairn-dev sizes"))
	return cairnwallet.Derive(seed[:], index)
}

// shape is one transaction outline: how many inputs and how many outputs.
type shape struct {
	In  int
	Out int
}

func parseShape(s string) (shape, error) {
	inText, outText, ok := strings.Cut(s, ":")
	if !ok {
		return shape{}, fmt.Errorf("shape %q is not inputs:outputs", s)
	}
	in, err := strconv.Atoi(inText)
	if err != nil || in < 1 {
		return shape{}, fmt.Errorf("shape %q has a bad input count", s)
	}
	out, err := strconv.Atoi(outText)
	if err != nil || out < 1 {
		return shape{}, fmt.Errorf("shape %q has a bad output count", s)
	}
	return shape{In: in, Out: out}, nil
}

// buildShape assembles a signed transaction of the given outline. Signatures are
// real: the point of the command is the weight a real spend has, not an estimate.
func buildShape(s shape) (*wire.MsgTx, error) {
	tx := wire.NewMsgTx(2)

	inputs := make([]*cairnwallet.Key, s.In)
	for i := 0; i < s.In; i++ {
		key, err := sizeKey(uint32(i))
		if err != nil {
			return nil, err
		}
		inputs[i] = key

		var prev chainhash.Hash
		tx.AddTxIn(wire.NewTxIn(wire.NewOutPoint(&prev, uint32(i)), nil, nil))
	}

	for i := 0; i < s.Out; i++ {
		key, err := sizeKey(uint32(100 + i))
		if err != nil {
			return nil, err
		}
		script, err := key.Script()
		if err != nil {
			return nil, err
		}
		tx.AddTxOut(wire.NewTxOut(1_000, script))
	}

	for i := 0; i < s.In; i++ {
		script, err := inputs[i].Script()
		if err != nil {
			return nil, err
		}
		if err := cairnwallet.SignHybrid(tx, i, script, 2_000, inputs[i]); err != nil {
			return nil, err
		}
		if err := cairnwallet.Verify(tx, i, script, 2_000); err != nil {
			return nil, err
		}
	}
	return tx, nil
}

// sizeOf reports the numbers a budget is written from.
func sizeOf(tx *wire.MsgTx) (base, total, weight, vsize int64, ecSig int) {
	base = int64(tx.SerializeSizeStripped())
	total = int64(tx.SerializeSize())
	weight = blockchain.GetTransactionWeight(btcutil.NewTx(tx))
	vsize = (weight + 3) / 4
	if len(tx.TxIn) > 0 && len(tx.TxIn[0].Witness) > 1 {
		ecSig = len(tx.TxIn[0].Witness[1])
	}
	return
}

func cmdSizes(args []string) {
	fs := flag.NewFlagSet("sizes", flag.ExitOnError)
	list := fs.String("shapes", "1:1,1:2,2:1,2:2", "transaction outlines to measure")
	fs.Parse(args)

	fmt.Printf("%-8s %-4s %-4s %-6s %-7s %-7s %-7s %s\n",
		"shape", "in", "out", "ecsig", "base", "total", "weight", "vsize")
	for _, item := range strings.Split(*list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		s, err := parseShape(item)
		if err != nil {
			fatal(err)
		}
		tx, err := buildShape(s)
		if err != nil {
			fatal(err)
		}
		base, total, weight, vsize, ecSig := sizeOf(tx)
		fmt.Printf("%-8s %-4d %-4d %-6d %-7d %-7d %-7d %d\n",
			item, s.In, s.Out, ecSig, base, total, weight, vsize)
	}
}
