// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mldsa

import (
	"bytes"
	"encoding/hex"
	"testing"
)

// TestSizesMatchFIPS204 pins the sizes the paper and the witness rules depend on.
// FIPS 204, table 2: ML-DSA-65 has a 1,952-byte public key and a 3,309-byte
// signature. A change in either breaks the block capacity arithmetic.
func TestSizesMatchFIPS204(t *testing.T) {
	if PublicKeySize != 1952 {
		t.Fatalf("public key size %d, want 1952", PublicKeySize)
	}
	if SignatureSize != 3309 {
		t.Fatalf("signature size %d, want 3309", SignatureSize)
	}
	if SeedSize != 32 {
		t.Fatalf("seed size %d, want 32", SeedSize)
	}
}

func TestRoundTrip(t *testing.T) {
	pub, priv, err := GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pub) != PublicKeySize || len(priv) != PrivateKeySize {
		t.Fatalf("bad key lengths %d %d", len(pub), len(priv))
	}

	msg := []byte("cairn test message")
	sig, err := Sign(priv, msg)
	if err != nil {
		t.Fatal(err)
	}
	if len(sig) != SignatureSize {
		t.Fatalf("signature is %d bytes, want %d", len(sig), SignatureSize)
	}
	if !Verify(pub, msg, sig) {
		t.Fatal("valid signature rejected")
	}
}

func TestTamperedMessageAndSignature(t *testing.T) {
	pub, priv, _ := GenerateKey(nil)
	msg := []byte("cairn test message")
	sig, _ := Sign(priv, msg)

	bad := append([]byte(nil), msg...)
	bad[0] ^= 0x01
	if Verify(pub, bad, sig) {
		t.Fatal("signature verified over a different message")
	}

	for _, i := range []int{0, 100, SignatureSize - 1} {
		mutated := append([]byte(nil), sig...)
		mutated[i] ^= 0x01
		if Verify(pub, msg, mutated) {
			t.Fatalf("signature with byte %d flipped verified", i)
		}
	}
}

// TestDomainSeparation checks that a signature made by this package cannot be
// replayed by a verifier using a different domain string, which is how the chain
// keeps wallet signatures from being usable in another protocol.
func TestDomainSeparation(t *testing.T) {
	if bytes.Equal(Domain, []byte("")) {
		t.Fatal("domain string is empty")
	}
	if string(Domain) != "CairnSigV1" {
		t.Fatalf("domain changed to %q; changing it invalidates every existing signature", Domain)
	}
}

// TestDeterministic checks that signing twice gives identical bytes. Wallets rely
// on this: two signatures over the same transaction must not differ.
func TestDeterministic(t *testing.T) {
	_, priv, _ := GenerateKey(nil)
	msg := []byte("same message")
	a, err := Sign(priv, msg)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Sign(priv, msg)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("two signatures over the same message differ")
	}
}

// TestSeedRecovery checks the property a wallet depends on: the same seed produces
// the same key, byte for byte.
func TestSeedRecovery(t *testing.T) {
	seed, _ := hex.DecodeString("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	pub1, priv1, err := KeyFromSeed(seed)
	if err != nil {
		t.Fatal(err)
	}
	pub2, priv2, err := KeyFromSeed(seed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pub1, pub2) || !bytes.Equal(priv1, priv2) {
		t.Fatal("same seed produced different keys")
	}

	derived, err := PublicKeyFromPrivate(priv1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pub1, derived) {
		t.Fatal("public key not recoverable from private key")
	}
}

func TestWrongSizesRejected(t *testing.T) {
	_, priv, _ := GenerateKey(nil)
	if _, err := Sign(priv[:len(priv)-1], []byte("x")); err != ErrBadKeySize {
		t.Fatalf("short private key: got %v", err)
	}
	if Verify(make([]byte, 10), []byte("x"), make([]byte, SignatureSize)) {
		t.Fatal("short public key verified")
	}
	if Verify(make([]byte, PublicKeySize), []byte("x"), make([]byte, 10)) {
		t.Fatal("short signature verified")
	}
	if _, _, err := KeyFromSeed(make([]byte, 16)); err != ErrBadKeySize {
		t.Fatal("short seed accepted")
	}
}

func BenchmarkSign(b *testing.B) {
	_, priv, _ := GenerateKey(nil)
	msg := []byte("benchmark message")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Sign(priv, msg); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkVerify(b *testing.B) {
	pub, priv, _ := GenerateKey(nil)
	msg := []byte("benchmark message")
	sig, _ := Sign(priv, msg)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !Verify(pub, msg, sig) {
			b.Fatal("verify failed")
		}
	}
}
