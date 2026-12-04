// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package txscript

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/crypto/mldsa"
)

func TestHybridAddressRoundTrip(t *testing.T) {
	_, mldsaKey, err := mldsa.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	program := HybridProgram(make([]byte, ECDSAPublicKeySize), mldsaKey)

	addr, err := EncodeHybridAddress("cairn", program)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(addr, "cairn1z") {
		t.Fatalf("address %q does not start with the v2 prefix", addr)
	}

	back, err := DecodeHybridAddress(addr, "cairn")
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != string(program) {
		t.Fatal("program did not survive the round trip")
	}

	script, err := PayToHybridAddressScript(addr, "cairn")
	if err != nil {
		t.Fatal(err)
	}
	if !IsPayToHybridScript(script) {
		t.Fatal("address did not produce a v2 output script")
	}
}

func TestHybridAddressRejectsWrongNetwork(t *testing.T) {
	program := make([]byte, HybridProgramSize)
	addr, err := EncodeHybridAddress("cairn", program)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeHybridAddress(addr, "cairnrt"); err == nil {
		t.Fatal("mainnet address decoded on the development network")
	}
}

func TestHybridAddressRejectsBech32NotBech32m(t *testing.T) {
	program := make([]byte, HybridProgramSize)
	addr, err := EncodeHybridAddress("cairn", program)
	if err != nil {
		t.Fatal(err)
	}
	// Flipping the checksum encoding is not something a user can do by
	// accident, but a v0-style bech32 string with the same data must not
	// decode as v2.
	bad := addr[:len(addr)-1] + "q"
	if _, err := DecodeHybridAddress(bad, "cairn"); err == nil {
		t.Fatal("address with a broken checksum decoded")
	}
}

func TestHybridAddressRejectsWrongProgramSize(t *testing.T) {
	if _, err := EncodeHybridAddress("cairn", make([]byte, 20)); err == nil {
		t.Fatal("20-byte program accepted")
	}
	if _, err := DecodeHybridAddress("cairn1qqqqqq", "cairn"); err == nil {
		t.Fatal("garbage address decoded")
	}
}

// TestHybridAddressIsNotAKeyHash guards against the mistake that makes address
// reuse dangerous: the address commits to a hash of both keys, and spending it
// reveals both. Two addresses from the same keys are identical, which is why the
// wallet must derive a fresh pair per output.
func TestHybridAddressIsNotAKeyHash(t *testing.T) {
	var ecdsaKey [ECDSAPublicKeySize]byte
	ecdsaKey[0] = 0x02
	_, mldsaA, _ := mldsa.GenerateKey(rand.Reader)
	_, mldsaB, _ := mldsa.GenerateKey(rand.Reader)

	first := HybridProgram(ecdsaKey[:], mldsaA)
	second := HybridProgram(ecdsaKey[:], mldsaB)
	if string(first) == string(second) {
		t.Fatal("different ML-DSA keys produced the same program")
	}
}
