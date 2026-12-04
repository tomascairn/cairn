// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// Package mldsa wraps ML-DSA-65 (FIPS 204) for Cairn.
//
// Cairn signs every output with two schemes and requires both to verify: an
// ECDSA signature over secp256k1, which is what the rest of the Bitcoin family
// uses, and an ML-DSA-65 signature. The second exists because the first is broken
// by Shor's algorithm, and the first is kept because the second rests on lattice
// assumptions that are younger than elliptic curves.
//
// ML-DSA is stateless. A private key is a 32-byte seed expanded on demand; the
// same key signs any number of messages, and nothing has to be remembered between
// signatures. That is the property QRL's XMSS lacks: there, each key signs once,
// an address holds a fixed number of them, and a wallet that loses its position
// loses the funds.
package mldsa

import (
	"crypto/rand"
	"errors"
	"io"

	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
)

const (
	// SeedSize is the size of the seed a private key is derived from.
	SeedSize = mldsa65.SeedSize

	// PublicKeySize is the size of an ML-DSA-65 public key in bytes.
	PublicKeySize = mldsa65.PublicKeySize

	// SignatureSize is the size of an ML-DSA-65 signature in bytes.
	SignatureSize = mldsa65.SignatureSize

	// PrivateKeySize is the size of an expanded private key in bytes.
	PrivateKeySize = mldsa65.PrivateKeySize
)

// Domain separates Cairn signatures from any other use of the same key. FIPS 204
// mixes it into the message, so a signature produced for another protocol cannot
// be replayed here even if the key is shared.
var Domain = []byte("CairnSigV1")

// ErrBadKeySize is returned when a key does not have the expected length.
var ErrBadKeySize = errors.New("mldsa: wrong key size")

// GenerateKey returns a fresh key pair.
func GenerateKey(random io.Reader) (pub, priv []byte, err error) {
	if random == nil {
		random = rand.Reader
	}
	pk, sk, err := mldsa65.GenerateKey(random)
	if err != nil {
		return nil, nil, err
	}
	return pk.Bytes(), sk.Bytes(), nil
}

// KeyFromSeed derives a key pair from a 32-byte seed. The same seed always gives
// the same key, which is what makes a wallet recoverable from a mnemonic.
func KeyFromSeed(seed []byte) (pub, priv []byte, err error) {
	if len(seed) != SeedSize {
		return nil, nil, ErrBadKeySize
	}
	var s [SeedSize]byte
	copy(s[:], seed)
	pk, sk := mldsa65.NewKeyFromSeed(&s)
	return pk.Bytes(), sk.Bytes(), nil
}

// PublicKeyFromPrivate returns the public key belonging to a private key.
func PublicKeyFromPrivate(priv []byte) ([]byte, error) {
	if len(priv) != PrivateKeySize {
		return nil, ErrBadKeySize
	}
	var sk mldsa65.PrivateKey
	if err := sk.UnmarshalBinary(priv); err != nil {
		return nil, err
	}
	return sk.Public().(*mldsa65.PublicKey).Bytes(), nil
}

// Sign signs msg and returns a SignatureSize-byte signature. The signature is
// deterministic: the same key and message always produce the same bytes, so a
// re-signed transaction is byte-identical and cannot be used to fingerprint a
// wallet by the randomness in its signatures.
func Sign(priv, msg []byte) ([]byte, error) {
	if len(priv) != PrivateKeySize {
		return nil, ErrBadKeySize
	}
	var sk mldsa65.PrivateKey
	if err := sk.UnmarshalBinary(priv); err != nil {
		return nil, err
	}
	sig := make([]byte, SignatureSize)
	if err := mldsa65.SignTo(&sk, msg, Domain, false, sig); err != nil {
		return nil, err
	}
	return sig, nil
}

// Verify reports whether sig is a valid signature over msg by pub. A signature of
// the wrong length is not an error, it is a failed verification.
func Verify(pub, msg, sig []byte) bool {
	if len(pub) != PublicKeySize || len(sig) != SignatureSize {
		return false
	}
	var pk mldsa65.PublicKey
	if err := pk.UnmarshalBinary(pub); err != nil {
		return false
	}
	return mldsa65.Verify(&pk, msg, Domain, sig)
}
