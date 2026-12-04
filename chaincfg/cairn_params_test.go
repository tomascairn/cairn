// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package chaincfg

import (
	"math/big"
	"testing"
)

// hashToBig reverses a block hash, which chainhash stores little-endian, into
// the big-endian number the proof-of-work comparison uses. The blockchain
// package has this as HashToBig, but blockchain imports this one.
func hashToBig(h [32]byte) *big.Int {
	reversed := make([]byte, 32)
	for i := range h {
		reversed[i] = h[31-i]
	}
	return new(big.Int).SetBytes(reversed)
}

func cairnNetworks() map[string]*Params {
	return map[string]*Params{
		"CairnParams":     &CairnParams,
		"CairnTestParams": &CairnTestParams,
	}
}

// TestCairnGenesisIsMinedAtItsOwnLimit: the genesis block is the one block no
// node validates, so nothing else would catch a genesis mined at a target the
// chain's own rules forbid. A live chain whose first block could not have been
// produced by its own rules is not a chain, it is an assertion.
func TestCairnGenesisIsMinedAtItsOwnLimit(t *testing.T) {
	for name, p := range cairnNetworks() {
		header := p.GenesisBlock.Header
		limit := compactToBig(header.Bits)

		if header.Bits != p.PowLimitBits {
			t.Errorf("%s: genesis bits 0x%08x, network limit 0x%08x",
				name, header.Bits, p.PowLimitBits)
		}
		// The compact encoding rounds down, so the target the bits express is
		// at most the limit and usually a hair under it.
		if limit.Cmp(p.PowLimit) > 0 {
			t.Errorf("%s: genesis target %x is easier than the limit %x",
				name, limit, p.PowLimit)
		}
		if work := hashToBig(p.GenesisBlock.BlockHash()); work.Cmp(limit) > 0 {
			t.Errorf("%s: genesis hash does not meet the target it claims", name)
		}
		if hash := p.GenesisBlock.BlockHash(); !p.GenesisHash.IsEqual(&hash) {
			t.Errorf("%s: GenesisHash %s, block hashes to %s",
				name, p.GenesisHash, hash)
		}
	}
}

// TestCairnMainNetIsNotMinedAtTheSimnetLimit: the limit this chain inherits by
// default is simnet's, which allows the easiest target the format can express.
// At that limit a single laptop out-mines the network forever, because the cap
// on difficulty is the cap on how hard the chain can ever be.
func TestCairnMainNetIsNotMinedAtTheSimnetLimit(t *testing.T) {
	if CairnParams.PowLimitBits == SimNetParams.PowLimitBits {
		t.Fatalf("mainnet limit 0x%08x is simnet's", CairnParams.PowLimitBits)
	}
	if CairnParams.PowLimit.Cmp(SimNetParams.PowLimit) >= 0 {
		t.Fatalf("mainnet limit %x is not tighter than simnet's %x",
			CairnParams.PowLimit, SimNetParams.PowLimit)
	}
	if CairnParams.PowLimitBits != 0x1d00ffff {
		t.Errorf("mainnet limit 0x%08x, want Bitcoin's 0x1d00ffff",
			CairnParams.PowLimitBits)
	}
}

// TestCairnNetworksHaveDistinctGenesis: two networks with different rules and
// different addresses must not answer to the same genesis hash. Anything that
// compares the hash alone — an explorer, a log, a peer on the wrong magic —
// would otherwise take a test chain for the chain.
func TestCairnNetworksHaveDistinctGenesis(t *testing.T) {
	if CairnParams.GenesisHash.IsEqual(CairnTestParams.GenesisHash) {
		t.Fatalf("both networks start from %s", CairnParams.GenesisHash)
	}
	if CairnParams.GenesisBlock.Transactions[0].TxIn[0].SignatureScript == nil {
		t.Fatal("mainnet genesis has no coinbase message")
	}
	mainMsg := string(CairnParams.GenesisBlock.Transactions[0].TxIn[0].SignatureScript)
	testMsg := string(CairnTestParams.GenesisBlock.Transactions[0].TxIn[0].SignatureScript)
	if mainMsg == testMsg {
		t.Fatalf("both networks carry the same coinbase message %q", mainMsg)
	}
}
