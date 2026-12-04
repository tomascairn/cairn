// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// genesisgen mines a Cairn genesis block and prints it as Go source.
//
// The genesis block is the one block in a chain that no other node validates;
// it is simply asserted by the software. That is why it must be mined before
// the chain is bootstrapped and never changed afterwards. Changing it later is
// the same as starting a different chain.
//
// One genesis per network, on purpose: the live chain and the development chain
// must not share a hash. Anything that compares genesis hashes — an explorer, a
// log line, a peer pointed at the wrong magic — would otherwise take a chain of
// worthless test coins for the chain itself.
//
// Usage:
//
//	go run ./cmd/genesisgen -name cairn -bits 0x1d00ffff -workers 32 \
//	  -message "Cairn genesis 2026-12-03: Bitcoin's subsidy ends, Cairn's does not."
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"flag"
	"fmt"
	"math/big"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/btcsuite/btcd/blockchain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/chainhash/v2"
	"github.com/btcsuite/btcd/wire/v2"
)

func mustHash(tx *wire.MsgTx) chainhash.Hash {
	return tx.TxHash()
}

func main() {
	name := flag.String("name", "cairn", "variable prefix in the emitted source")
	message := flag.String("message", "Cairn genesis 2026-12-03: Bitcoin's subsidy ends, Cairn's does not.", "coinbase script message")
	unixTime := flag.Int64("time", time.Now().Unix(), "genesis timestamp")
	bits := flag.Uint("bits", 0x1d00ffff, "compact difficulty bits")
	value := flag.Int64("value", 50*1e8, "genesis output value in pebbles")
	workers := flag.Int("workers", 8, "mining threads")
	flag.Parse()

	// Coinbase transaction. Its scriptSig carries the message, unspendable and
	// never validated because this block is asserted rather than checked.
	coinbase := wire.NewMsgTx(1)
	coinbase.AddTxIn(&wire.TxIn{
		PreviousOutPoint: wire.OutPoint{Index: wire.MaxPrevOutIndex},
		SignatureScript:  []byte(*message),
		Sequence:         wire.MaxTxInSequenceNum,
	})
	// The output the chain pays its first fifty coins to: a witness version 2
	// program derived from a fixed string. No key pair is known whose
	// concatenation hashes to it, so the coins are unspendable, which is the
	// intent, and the shape is the one every later output must have.
	program := sha256.Sum256([]byte("cairn genesis output, no keys exist"))
	coinbase.AddTxOut(&wire.TxOut{Value: *value, PkScript: append([]byte{0x52, 0x20}, program[:]...)})

	merkleRoot := mustHash(coinbase)
	target := blockchain.CompactToBig(uint32(*bits))

	header := wire.BlockHeader{
		Version:    1,
		PrevBlock:  chainhash.Hash{},
		MerkleRoot: merkleRoot,
		Timestamp:  time.Unix(*unixTime, 0),
		Bits:       uint32(*bits),
	}

	// Mine: the genesis nonce must satisfy the same proof-of-work rule as every
	// later block, because peers compare chain work starting from block 1.
	mined := mine(header, target, *workers)

	emit(*name, mined, coinbase, merkleRoot)
}

// mine covers the whole 32-bit nonce space with several goroutines and returns
// the first header that meets the target. At the live chain's limit that is a
// few billion hashes, which one goroutine would spend the better part of an
// hour on.
func mine(header wire.BlockHeader, target *big.Int, workers int) wire.BlockHeader {
	start := time.Now()

	// The 80-byte serialization is fixed except for the nonce, so the fast path
	// writes it by hand and hashes only the nonce word. It is checked against
	// wire's own serializer on the first header, because a byte out of place
	// here would mine a block that no other node agrees with.
	if got, want := fastHash(&header), header.BlockHash(); got != want {
		fmt.Fprintf(os.Stderr, "fast hash %s disagrees with wire %s\n", got, want)
		os.Exit(1)
	}

	results := make(chan wire.BlockHeader, workers)
	var found atomic.Bool

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(offset, stride uint32) {
			defer wg.Done()
			var buf [80]byte
			writeHeaderBytes(&buf, &header)
			h := header
			for nonce := offset; !found.Load(); nonce += stride {
				binary.LittleEndian.PutUint32(buf[76:], nonce)
				first := sha256.Sum256(buf[:])
				second := sha256.Sum256(first[:])
				if satisfied(&second, target) {
					h.Nonce = nonce
					results <- h
					found.Store(true)
					return
				}
				if nonce+stride < nonce { // the 32-bit space wrapped
					return
				}
			}
		}(uint32(w), uint32(workers))
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	h, ok := <-results
	if !ok {
		fmt.Fprintln(os.Stderr, "no nonce found in the 32-bit space at these bits")
		os.Exit(1)
	}
	// The fast path is checked again on the block it actually found, by the
	// code every other node runs.
	if wireHash := h.BlockHash(); blockchain.HashToBig(&wireHash).Cmp(target) > 0 {
		fmt.Fprintf(os.Stderr, "mined header fails wire's own check: %s\n", wireHash)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "mined in %s with %d workers\n",
		time.Since(start).Round(time.Second), workers)
	return h
}

// writeHeaderBytes lays out the header exactly as wire does: little-endian words
// around the two hashes, which are held in the internal (reversed) order.
func writeHeaderBytes(buf *[80]byte, h *wire.BlockHeader) {
	binary.LittleEndian.PutUint32(buf[0:], uint32(h.Version))
	copy(buf[4:36], h.PrevBlock[:])
	copy(buf[36:68], h.MerkleRoot[:])
	binary.LittleEndian.PutUint32(buf[68:], uint32(h.Timestamp.Unix()))
	binary.LittleEndian.PutUint32(buf[72:], h.Bits)
	binary.LittleEndian.PutUint32(buf[76:], h.Nonce)
}

func fastHash(h *wire.BlockHeader) chainhash.Hash {
	var buf [80]byte
	writeHeaderBytes(&buf, h)
	first := sha256.Sum256(buf[:])
	second := sha256.Sum256(first[:])
	var out chainhash.Hash
	copy(out[:], second[:])
	return out
}

// satisfied compares the double SHA-256 with the target. The digest is read
// big-endian only after reversal, because a block hash is displayed reversed
// and it is the displayed value the target bounds.
func satisfied(hash *[32]byte, target *big.Int) bool {
	var displayed [32]byte
	for i := range hash {
		displayed[i] = hash[31-i]
	}
	var work big.Int
	work.SetBytes(displayed[:])
	return work.Cmp(target) <= 0
}

func emit(name string, h wire.BlockHeader, cb *wire.MsgTx, merkle chainhash.Hash) {
	w := os.Stdout
	hash := h.BlockHash()
	fmt.Fprintf(w, "// %sGenesisHash is the hash of the first block in the %s chain.\n", name, name)
	fmt.Fprintf(w, "var %sGenesisHash = chainhash.Hash([chainhash.HashSize]byte{\n", name)
	writeBytes(w, hash[:])
	fmt.Fprintf(w, "})\n\n")

	fmt.Fprintf(w, "// %sGenesisMerkleRoot is the merkle root of the %s genesis coinbase.\n", name, name)
	fmt.Fprintf(w, "var %sGenesisMerkleRoot = chainhash.Hash([chainhash.HashSize]byte{\n", name)
	writeBytes(w, merkle[:])
	fmt.Fprintf(w, "})\n\n")

	fmt.Fprintf(w, "// %sGenesisBlock is the first block of the %s chain.\n", name, name)
	fmt.Fprintf(w, "var %sGenesisBlock = wire.MsgBlock{\n", name)
	fmt.Fprintf(w, "	Header: wire.BlockHeader{\n")
	fmt.Fprintf(w, "		Version:    %d,\n", h.Version)
	fmt.Fprintf(w, "		PrevBlock:  chainhash.Hash{},\n")
	fmt.Fprintf(w, "		MerkleRoot: %sGenesisMerkleRoot,\n", name)
	fmt.Fprintf(w, "\t\tTimestamp:  time.Unix(%d, 0), // %s\n", h.Timestamp.Unix(), h.Timestamp.UTC().Format(time.RFC3339))
	fmt.Fprintf(w, "\t\tBits:       0x%08x,\n", h.Bits)
	fmt.Fprintf(w, "\t\tNonce:      0x%08x,\n", h.Nonce)
	fmt.Fprintf(w, "\t},\n")
	fmt.Fprintf(w, "\tTransactions: []*wire.MsgTx{{\n")
	fmt.Fprintf(w, "\t\tVersion: %d,\n", cb.Version)
	fmt.Fprintf(w, "\t\tTxIn: []*wire.TxIn{{\n")
	fmt.Fprintf(w, "\t\t\tPreviousOutPoint: wire.OutPoint{Index: 0xffffffff},\n")
	fmt.Fprintf(w, "\t\t\tSignatureScript: []byte{\n")
	writeBytes(w, cb.TxIn[0].SignatureScript)
	fmt.Fprintf(w, "\t\t\t},\n")
	fmt.Fprintf(w, "\t\t\tSequence: 0xffffffff,\n")
	fmt.Fprintf(w, "\t\t}},\n")
	fmt.Fprintf(w, "\t\tTxOut: []*wire.TxOut{{\n")
	fmt.Fprintf(w, "\t\t\tValue:    %d,\n", cb.TxOut[0].Value)
	fmt.Fprintf(w, "\t\t\tPkScript: []byte{\n")
	writeBytes(w, cb.TxOut[0].PkScript)
	fmt.Fprintf(w, "\t\t\t},\n")
	fmt.Fprintf(w, "\t\t}},\n")
	fmt.Fprintf(w, "\t}},\n")
	fmt.Fprintf(w, "}\n")

	fmt.Fprintf(os.Stderr, "\ndisplayed hash: %s\ntimestamp: %s\nnonce: %d\n",
		hash, h.Timestamp.UTC().Format(time.RFC3339), h.Nonce)
	_ = chaincfg.CairnParams // keep the import meaningful for future use
}

func writeBytes(w *os.File, b []byte) {
	for i, c := range b {
		if i%8 == 0 {
			fmt.Fprintf(w, "\t\t")
		}
		fmt.Fprintf(w, "0x%02x, ", c)
		if i%8 == 7 {
			fmt.Fprintf(w, "\n")
		}
	}
	if len(b)%8 != 0 {
		fmt.Fprintf(w, "\n")
	}
}
