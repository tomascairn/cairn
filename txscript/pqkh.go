// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package txscript

import (
	"bytes"
	"crypto/sha256"
	"fmt"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/ecdsa"
	"github.com/btcsuite/btcd/crypto/mldsa"
	"github.com/btcsuite/btcd/wire/v2"
)

// Cairn spends with two signatures, and this file defines the only output type
// the chain has.
//
// Witness version 2 commits to the hash of both public keys. An unspent output
// therefore reveals nothing about the keys it will be spent with, which is the
// property Bitcoin's early pay-to-public-key outputs lacked: their keys have been
// on chain since 2009 and no upgrade can take them back.
//
// There is no script tree and no key path, because there is nothing to script.
// A spend presents four items:
//
//	mldsa signature, ecdsa signature, ecdsa public key, mldsa public key
//
// and both signatures must verify over the same digest. Requiring the pair is
// deliberate: if lattices fall, secp256k1 still holds; if elliptic curves fall,
// ML-DSA still holds.

const (
	// HybridWitnessVersion is the witness version of every spendable output on
	// Cairn. Version 0 and version 1 rules are inherited from Bitcoin and are
	// not used by this chain, but the code remains so the engine stays a superset.
	HybridWitnessVersion = 2

	// HybridProgramSize is the length of the witness program: sha256 over the
	// concatenation of the two public keys.
	HybridProgramSize = 32

	// HybridWitnessItems is the number of stack items a spend must present.
	HybridWitnessItems = 4

	// ECDSAPublicKeySize is the size of a compressed secp256k1 public key.
	ECDSAPublicKeySize = 33
)

// HybridProgram returns the witness program committing to both public keys.
func HybridProgram(ecdsaKey, mldsaKey []byte) []byte {
	h := sha256.New()
	h.Write(ecdsaKey)
	h.Write(mldsaKey)
	return h.Sum(nil)
}

// PayToHybridScript returns the output script for a pair of public keys:
// OP_2 followed by a 32-byte push of the program.
func PayToHybridScript(ecdsaKey, mldsaKey []byte) ([]byte, error) {
	if len(ecdsaKey) != ECDSAPublicKeySize {
		return nil, fmt.Errorf("ecdsa public key is %d bytes, want %d",
			len(ecdsaKey), ECDSAPublicKeySize)
	}
	if len(mldsaKey) != mldsa.PublicKeySize {
		return nil, fmt.Errorf("ml-dsa public key is %d bytes, want %d",
			len(mldsaKey), mldsa.PublicKeySize)
	}

	program := HybridProgram(ecdsaKey, mldsaKey)
	script := make([]byte, 0, 2+len(program))
	script = append(script, OP_2, byte(len(program)))
	script = append(script, program...)
	return script, nil
}

// IsPayToHybridScript reports whether the script is a version 2 witness program.
func IsPayToHybridScript(script []byte) bool {
	return len(script) == 2+HybridProgramSize &&
		script[0] == OP_2 && script[1] == HybridProgramSize
}

// HybridWitness assembles the witness for a spend. The signatures must already
// cover the same sighash; this function does not sign.
func HybridWitness(mldsaSig, ecdsaSig, ecdsaKey, mldsaKey []byte) wire.TxWitness {
	return wire.TxWitness{mldsaSig, ecdsaSig, ecdsaKey, mldsaKey}
}

// verifyHybridKeySpend validates a version 2 spend against the witness program
// already extracted by the engine.
func (vm *Engine) verifyHybridKeySpend(witness wire.TxWitness) error {
	if len(witness) != HybridWitnessItems {
		return scriptError(ErrWitnessProgramMismatch,
			fmt.Sprintf("hybrid spend needs %d witness items, got %d",
				HybridWitnessItems, len(witness)))
	}

	mldsaSig, ecdsaSig := witness[0], witness[1]
	ecdsaKey, mldsaKey := witness[2], witness[3]

	if len(ecdsaKey) != ECDSAPublicKeySize {
		return scriptError(ErrPubKeyType,
			fmt.Sprintf("ecdsa public key is %d bytes", len(ecdsaKey)))
	}
	if len(mldsaKey) != mldsa.PublicKeySize {
		return scriptError(ErrPubKeyType,
			fmt.Sprintf("ml-dsa public key is %d bytes", len(mldsaKey)))
	}
	if len(mldsaSig) != mldsa.SignatureSize {
		return scriptError(ErrSigTooShort,
			fmt.Sprintf("ml-dsa signature is %d bytes, want %d",
				len(mldsaSig), mldsa.SignatureSize))
	}

	// The program must commit to exactly these keys. A spend that presents a
	// different pair is spending an output it does not own.
	program := HybridProgram(ecdsaKey, mldsaKey)
	if !bytes.Equal(program, vm.witnessProgram) {
		return scriptError(ErrWitnessProgramMismatch,
			"public keys do not match the witness program")
	}

	prevOut := vm.prevOutFetcher.FetchPrevOutput(
		vm.tx.TxIn[vm.txIdx].PreviousOutPoint,
	)
	if prevOut == nil {
		return fmt.Errorf("previous output not available for sighash")
	}

	// Both signatures cover the same digest, computed with the witness program
	// as the script code so a signature cannot be replayed against another
	// output type.
	scriptCode := make([]byte, 0, 2+len(vm.witnessProgram))
	scriptCode = append(scriptCode, OP_2, byte(len(vm.witnessProgram)))
	scriptCode = append(scriptCode, vm.witnessProgram...)

	hash, err := CalcWitnessSigHash(
		scriptCode, vm.hashCache, SigHashAll, &vm.tx, vm.txIdx,
		prevOut.Value,
	)
	if err != nil {
		return err
	}

	// Classical half.
	pubKey, err := btcec.ParsePubKey(ecdsaKey)
	if err != nil {
		return scriptError(ErrPubKeyType, err.Error())
	}
	sig, err := ecdsa.ParseDERSignature(ecdsaSig)
	if err != nil {
		return scriptError(ErrSigInvalidDataLen, err.Error())
	}
	if !sig.Verify(hash, pubKey) {
		return scriptError(ErrEvalFalse, "ecdsa signature failed")
	}

	// Post-quantum half.
	if !mldsa.Verify(mldsaKey, hash, mldsaSig) {
		return scriptError(ErrEvalFalse, "ml-dsa signature failed")
	}

	// Verification passed; leave the engine in the state CheckErrorCondition
	// expects, one true element.
	vm.SetStack(wire.TxWitness{{0x01}})
	return nil
}
