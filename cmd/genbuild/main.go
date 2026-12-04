// Command genbuild re-derives each network's genesis block from its own coinbase
// and checks that what chaincfg asserts is what those rules produce.
//
// It used to mine a fresh nonce on every run, which made it a second miner: the
// day the live chain stopped using simnet's nearly free proof-of-work limit, the
// same tool printed "no nonce found" and its agreement with the binary was gone
// without anyone noticing. Mining belongs in cmd/genesisgen, once per network.
// This is the other half — the claim re-derived and compared instead of read
// back — and it exits non-zero if any part of it disagrees.
package main

import (
	"crypto/sha256"
	"fmt"
	"os"

	"github.com/btcsuite/btcd/blockchain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/chainhash/v2"
	"github.com/btcsuite/btcd/wire/v2"
)

func main() {
	failed := false
	networks := []struct {
		name   string
		params *chaincfg.Params
	}{
		{"cairn", &chaincfg.CairnParams},
		{"cairntest", &chaincfg.CairnTestParams},
	}
	for _, n := range networks {
		if !check(n.name, n.params) {
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}

// check recomputes one genesis block from the transaction it stores and reports
// whether the result is the block the network claims.
func check(name string, params *chaincfg.Params) bool {
	src := params.GenesisBlock
	ok := true

	// The output the genesis pays to: a witness version 2 program derived from a
	// fixed string. No key pair is known whose concatenation hashes to it, so the
	// coins are unspendable, which is the intent.
	program := sha256.Sum256([]byte("cairn genesis output, no keys exist"))
	script := append([]byte{0x52, 0x20}, program[:]...)

	coinbase := src.Transactions[0].Copy()
	coinbase.TxOut[0].PkScript = script
	merkleRoot := coinbase.TxHash() // one transaction is its own merkle root

	block := wire.MsgBlock{
		Header: wire.BlockHeader{
			Version:    src.Header.Version,
			PrevBlock:  chainhash.Hash{},
			MerkleRoot: merkleRoot,
			Timestamp:  src.Header.Timestamp,
			Bits:       src.Header.Bits,
			Nonce:      src.Header.Nonce,
		},
		Transactions: []*wire.MsgTx{coinbase},
	}

	hash := block.Header.BlockHash()
	target := blockchain.CompactToBig(block.Header.Bits)

	if merkleRoot != src.Header.MerkleRoot {
		fmt.Printf("%s: merkle root %s, chaincfg stores %s\n",
			name, merkleRoot, src.Header.MerkleRoot)
		ok = false
	}
	if block.Header.Bits != params.PowLimitBits {
		fmt.Printf("%s: bits 0x%08x, network limit 0x%08x\n",
			name, block.Header.Bits, params.PowLimitBits)
		ok = false
	}
	if blockchain.HashToBig(&hash).Cmp(target) > 0 {
		fmt.Printf("%s: header does not meet its own target\n", name)
		ok = false
	}
	if hash != *params.GenesisHash {
		fmt.Printf("%s: block hashes to %s, chaincfg stores %s\n",
			name, hash, params.GenesisHash)
		ok = false
	}

	fmt.Printf("%s genesis\n", name)
	fmt.Printf("  timestamp : %s\n", block.Header.Timestamp.UTC().Format("2006-01-02T15:04:05Z"))
	fmt.Printf("  bits      : 0x%08x\n", block.Header.Bits)
	fmt.Printf("  nonce     : %d\n", block.Header.Nonce)
	printHash("merkleRoot", merkleRoot)
	printHash("blockHash ", hash)
	fmt.Printf("  script    : %x\n", script)
	fmt.Printf("  result    : %v\n\n", ok)
	return ok
}

func printHash(name string, h chainhash.Hash) {
	fmt.Printf("  %s:\n", name)
	for i := 0; i < len(h); i += 8 {
		end := i + 8
		if end > len(h) {
			end = len(h)
		}
		fmt.Printf("\t")
		for _, b := range h[i:end] {
			fmt.Printf("0x%02x, ", b)
		}
		fmt.Println()
	}
}
