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

// hybridFixture is a spendable output plus a valid spend of it.
type hybridFixture struct {
	prevScript []byte
	tx         *wire.MsgTx
	amount     int64
	ecdsaKey   []byte
	mldsaKey   []byte
	witness    wire.TxWitness
}

// newHybridFixture builds an output paying to a fresh key pair and a
// transaction spending it, with both signatures over the correct digest.
func newHybridFixture(t *testing.T) *hybridFixture {
	t.Helper()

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

	// The digest both signatures must cover.
	scriptCode := append([]byte{OP_2, byte(HybridProgramSize)},
		HybridProgram(ecdsaPub, mldsaPub)...)
	hash, err := CalcWitnessSigHash(
		scriptCode, NewTxSigHashes(tx, NewCannedPrevOutputFetcher(prevScript, 50_000)),
		SigHashAll, tx, 0, 50_000,
	)
	if err != nil {
		t.Fatal(err)
	}

	ecdsaSig := ecdsa.Sign(priv, hash)
	mldsaSig, err := mldsa.Sign(mldsaPriv, hash)
	if err != nil {
		t.Fatal(err)
	}

	return &hybridFixture{
		prevScript: prevScript,
		tx:         tx,
		amount:     50_000,
		ecdsaKey:   ecdsaPub,
		mldsaKey:   mldsaPub,
		witness:    HybridWitness(mldsaSig, ecdsaSig.Serialize(), ecdsaPub, mldsaPub),
	}
}

func (f *hybridFixture) engine(witness wire.TxWitness) (*Engine, error) {
	f.tx.TxIn[0].Witness = witness
	fetcher := NewCannedPrevOutputFetcher(f.prevScript, f.amount)
	return NewEngine(
		f.prevScript, f.tx, 0, StandardVerifyFlags, nil,
		NewTxSigHashes(f.tx, fetcher), f.amount, fetcher,
	)
}

func (f *hybridFixture) execute(t *testing.T, witness wire.TxWitness) error {
	t.Helper()
	vm, err := f.engine(witness)
	if err != nil {
		return err
	}
	return vm.Execute()
}

// TestHybridSpendValid is the gate: a spend presenting both correct signatures
// must be accepted by the script engine.
func TestHybridSpendValid(t *testing.T) {
	f := newHybridFixture(t)
	if err := f.execute(t, f.witness); err != nil {
		t.Fatalf("valid hybrid spend rejected: %v", err)
	}
}

// TestHybridSpendRejectsBadMLDSA is the other half of the gate: one flipped byte
// in the post-quantum signature must be rejected by consensus, not by policy.
func TestHybridSpendRejectsBadMLDSA(t *testing.T) {
	f := newHybridFixture(t)
	w := append(wire.TxWitness(nil), f.witness...)
	bad := append([]byte(nil), w[0]...)
	bad[100] ^= 0x01
	w[0] = bad

	if err := f.execute(t, w); err == nil {
		t.Fatal("spend with a corrupted ML-DSA signature was accepted")
	}
}

func TestHybridSpendRejectsBadECDSA(t *testing.T) {
	f := newHybridFixture(t)
	w := append(wire.TxWitness(nil), f.witness...)
	bad := append([]byte(nil), w[1]...)
	bad[len(bad)-1] ^= 0x01
	w[1] = bad

	if err := f.execute(t, w); err == nil {
		t.Fatal("spend with a corrupted ECDSA signature was accepted")
	}
}

// TestHybridSpendRejectsWrongKeys checks the commitment: presenting a different
// key pair than the program commits to must fail before any signature is checked.
func TestHybridSpendRejectsWrongKeys(t *testing.T) {
	f := newHybridFixture(t)

	otherPub, _, err := mldsa.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w := append(wire.TxWitness(nil), f.witness...)
	w[3] = otherPub

	if err := f.execute(t, w); err == nil {
		t.Fatal("spend presenting keys not committed to by the program was accepted")
	}
}

func TestHybridSpendRejectsWrongWitnessCount(t *testing.T) {
	f := newHybridFixture(t)
	tooFew := f.witness[:3]
	if err := f.execute(t, tooFew); err == nil {
		t.Fatal("three-item witness accepted")
	}
	if err := f.execute(t, wire.TxWitness{f.witness[0]}); err == nil {
		t.Fatal("single-item witness accepted")
	}
}

// TestHybridSpendRejectsReplayAtOtherAmount checks that the digest binds the
// amount, so a signature cannot be reused against an output of a different value.
func TestHybridSpendRejectsReplayAtOtherAmount(t *testing.T) {
	f := newHybridFixture(t)
	f.amount = 49_999
	f.tx.TxIn[0].Witness = f.witness
	fetcher := NewCannedPrevOutputFetcher(f.prevScript, f.amount)
	vm, err := NewEngine(
		f.prevScript, f.tx, 0, StandardVerifyFlags, nil,
		NewTxSigHashes(f.tx, fetcher), f.amount, fetcher,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := vm.Execute(); err == nil {
		t.Fatal("signature verified against a different input amount")
	}
}

func TestPayToHybridScriptShape(t *testing.T) {
	f := newHybridFixture(t)
	if !IsPayToHybridScript(f.prevScript) {
		t.Fatal("output script not recognised as a v2 program")
	}
	if len(f.prevScript) != 34 {
		t.Fatalf("output script is %d bytes, want 34", len(f.prevScript))
	}
	if f.prevScript[0] != OP_2 || f.prevScript[1] != HybridProgramSize {
		t.Fatalf("unexpected prefix %x", f.prevScript[:2])
	}
}
