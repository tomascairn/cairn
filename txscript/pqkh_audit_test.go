// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package txscript

import (
	"crypto/rand"
	"testing"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/ecdsa"
	"github.com/btcsuite/btcd/crypto/mldsa"
	"github.com/btcsuite/btcd/wire/v2"
)

// These tests attack the spend rule rather than confirm it. Each one is a way a
// v2 output could be taken by someone who does not hold both keys.

// TestHybridRejectsExtraWitnessItem covers a witness padded with junk. Four items
// exactly, not at least four.
func TestHybridRejectsExtraWitnessItem(t *testing.T) {
	f := newHybridFixture(t)
	w := append(append(wire.TxWitness(nil), f.witness...), []byte{0x00})
	if err := f.execute(t, w); err == nil {
		t.Fatal("five-item witness accepted")
	}
}

// TestHybridRejectsRandomSignatures feeds random bytes into the verifier. A panic
// here would be a denial of service: any peer could crash a node with one
// transaction.
func TestHybridRejectsRandomSignatures(t *testing.T) {
	f := newHybridFixture(t)

	for i := 0; i < 300; i++ {
		w := append(wire.TxWitness(nil), f.witness...)

		sig := make([]byte, mldsa.SignatureSize)
		if _, err := rand.Read(sig); err != nil {
			t.Fatal(err)
		}
		w[0] = sig

		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panic on random signature: %v", r)
				}
			}()
			if err := f.execute(t, w); err == nil {
				t.Fatal("random signature accepted")
			}
		}()
	}
}

// TestHybridRejectsRandomECDSAKeys does the same for the classical half, where a
// malformed point could be a parser panic.
func TestHybridRejectsRandomECDSAKeys(t *testing.T) {
	f := newHybridFixture(t)

	for i := 0; i < 100; i++ {
		w := append(wire.TxWitness(nil), f.witness...)
		key := make([]byte, 33)
		if _, err := rand.Read(key); err != nil {
			t.Fatal(err)
		}
		w[2] = key

		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panic on random public key: %v", r)
				}
			}()
			if err := f.execute(t, w); err == nil {
				t.Fatal("random public key accepted")
			}
		}()
	}
}

// TestHybridRejectsReplayAtOtherOutpoint checks that a signature made for one
// output cannot be used on a second output paying the same program. Without this
// the digest would not bind the outpoint and a spend would be replayable.
func TestHybridRejectsReplayAtOtherOutpoint(t *testing.T) {
	f := newHybridFixture(t)

	// Same output script and amount, different position in the chain.
	// The fixture is kept for the reused witness below.
	f.tx.TxIn[0].PreviousOutPoint.Index = 7
	if err := f.execute(t, f.witness); err == nil {
		t.Fatal("signature replayed at another outpoint")
	}
}

// TestHybridRejectsOtherSighashType checks that a signature computed with a
// different sighash type does not verify. The rule fixes SigHashAll; nothing may
// opt out of it.
func TestHybridRejectsOtherSighashType(t *testing.T) {
	priv, err := btcec.NewPrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	ecdsaPub := priv.PubKey().SerializeCompressed()
	mldsaPub, mldsaPriv, err := mldsa.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	prevScript, err := PayToHybridScript(ecdsaPub, mldsaPub)
	if err != nil {
		t.Fatal(err)
	}
	prevTx := wire.NewMsgTx(2)
	prevTx.AddTxOut(&wire.TxOut{Value: 50_000, PkScript: prevScript})

	tx := wire.NewMsgTx(2)
	tx.AddTxIn(&wire.TxIn{
		PreviousOutPoint: wire.OutPoint{Hash: prevTx.TxHash(), Index: 0},
	})
	tx.AddTxOut(&wire.TxOut{Value: 49_000, PkScript: []byte{OP_TRUE}})

	scriptCode := append([]byte{OP_2, byte(HybridProgramSize)},
		HybridProgram(ecdsaPub, mldsaPub)...)
	hash, err := CalcWitnessSigHash(
		scriptCode, NewTxSigHashes(tx, NewCannedPrevOutputFetcher(prevScript, 50_000)),
		SigHashNone, tx, 0, 50_000,
	)
	if err != nil {
		t.Fatal(err)
	}

	ecdsaSig := ecdsa.Sign(priv, hash)
	mldsaSig, err := mldsa.Sign(mldsaPriv, hash)
	if err != nil {
		t.Fatal(err)
	}

	tx.TxIn[0].Witness = HybridWitness(mldsaSig, ecdsaSig.Serialize(),
		ecdsaPub, mldsaPub)

	fetcher := NewCannedPrevOutputFetcher(prevScript, 50_000)
	vm, err := NewEngine(prevScript, tx, 0, StandardVerifyFlags, nil,
		NewTxSigHashes(tx, fetcher), 50_000, fetcher)
	if err != nil {
		t.Fatal(err)
	}
	if err := vm.Execute(); err == nil {
		t.Fatal("signature over a SigHashNone digest was accepted")
	}
}

// TestShortWitnessProgramIsUnspendable records what happens to a version 2 program
// that is not 32 bytes. Consensus rules used to treat it as an unknown witness
// version, which is anyone-can-spend; the rule now rejects it instead, so coins
// paid to a malformed program are burned rather than stolen by whichever miner
// takes them first.
func TestShortWitnessProgramIsUnspendable(t *testing.T) {
	program := make([]byte, 31)
	script := append([]byte{OP_2, byte(len(program))}, program...)

	tx := wire.NewMsgTx(2)
	tx.AddTxIn(&wire.TxIn{
		PreviousOutPoint: wire.OutPoint{Hash: [32]byte{1}, Index: 0},
	})
	tx.AddTxOut(&wire.TxOut{Value: 1_000, PkScript: []byte{OP_TRUE}})
	tx.TxIn[0].Witness = wire.TxWitness{}

	// Consensus flags: no discourage flag, which is the case that mattered.
	consensusFlags := StandardVerifyFlags &^
		ScriptVerifyDiscourageUpgradeableWitnessProgram
	for name, flags := range map[string]ScriptFlags{
		"consensus": consensusFlags,
		"policy":    StandardVerifyFlags,
	} {
		fetcher := NewCannedPrevOutputFetcher(script, 10_000)
		vm, err := NewEngine(script, tx, 0, flags, nil,
			NewTxSigHashes(tx, fetcher), 10_000, fetcher)
		if err != nil {
			t.Fatalf("%s: engine refused to start: %v", name, err)
		}
		if err := vm.Execute(); err == nil {
			t.Fatalf("%s: 31-byte v2 program was spendable", name)
		}
	}
}
