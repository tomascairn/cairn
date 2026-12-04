// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package blockchain

import (
	"testing"

	"github.com/btcsuite/btcd/address/v2"
	"github.com/btcsuite/btcd/btcutil/v2"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/btcsuite/btcd/wire/v2"
)

func txWithOutput(script []byte, value int64) *btcutil.Tx {
	tx := wire.NewMsgTx(2)
	tx.AddTxIn(&wire.TxIn{PreviousOutPoint: wire.OutPoint{}})
	tx.AddTxOut(wire.NewTxOut(value, script))
	return btcutil.NewTx(tx)
}

// TestCairnRejectsLegacyOutputs is the rule that makes this chain post-quantum.
// Every script type Bitcoin inherited must be rejected, because each of them can
// be spent with an elliptic-curve signature alone.
func TestCairnRejectsLegacyOutputs(t *testing.T) {
	t.Parallel()

	hybrid, err := txscript.PayToHybridScript(make([]byte, 33), make([]byte, 1952))
	if err != nil {
		t.Fatal(err)
	}
	opReturn := []byte{txscript.OP_RETURN, 0x04, 'C', 'A', 'I', 'R'}

	p2pkh, err := txscript.PayToAddrScript(mustP2PKH(t))
	if err != nil {
		t.Fatal(err)
	}
	p2sh, err := txscript.PayToAddrScript(mustP2SH(t))
	if err != nil {
		t.Fatal(err)
	}
	p2wpkh, err := txscript.PayToAddrScript(mustP2WPKH(t))
	if err != nil {
		t.Fatal(err)
	}
	p2tr, err := txscript.PayToAddrScript(mustP2TR(t))
	if err != nil {
		t.Fatal(err)
	}

	rejected := map[string][]byte{
		"p2pkh":   p2pkh,
		"p2sh":    p2sh,
		"p2wpkh":  p2wpkh,
		"p2tr":    p2tr,
		"op_true": {txscript.OP_TRUE},
	}
	for name, script := range rejected {
		err := CheckCairnOutputs(txWithOutput(script, 1_000),
			&chaincfg.CairnParams)
		if err == nil {
			t.Fatalf("%s output accepted on Cairn", name)
		}
	}

	// The two shapes that are allowed.
	if err := CheckCairnOutputs(txWithOutput(hybrid, 1_000),
		&chaincfg.CairnParams); err != nil {
		t.Fatalf("hybrid output rejected: %v", err)
	}
	if err := CheckCairnOutputs(txWithOutput(opReturn, 0),
		&chaincfg.CairnParams); err != nil {
		t.Fatalf("zero-value OP_RETURN rejected: %v", err)
	}

	// A data output that carries value would destroy it.
	if err := CheckCairnOutputs(txWithOutput(opReturn, 1_000),
		&chaincfg.CairnParams); err == nil {
		t.Fatal("OP_RETURN carrying value was accepted")
	}

	// The rule belongs to Cairn alone; the inherited networks are untouched.
	if err := CheckCairnOutputs(txWithOutput(p2pkh, 1_000),
		&chaincfg.MainNetParams); err != nil {
		t.Fatalf("Bitcoin mainnet rejected a P2PKH output: %v", err)
	}
}

func mustP2PKH(t *testing.T) *address.AddressPubKeyHash {
	t.Helper()
	addr, err := address.NewAddressPubKeyHash(make([]byte, 20),
		&chaincfg.CairnParams)
	if err != nil {
		t.Fatal(err)
	}
	return addr
}

func mustP2SH(t *testing.T) *address.AddressScriptHash {
	t.Helper()
	addr, err := address.NewAddressScriptHash(make([]byte, 20),
		&chaincfg.CairnParams)
	if err != nil {
		t.Fatal(err)
	}
	return addr
}

func mustP2WPKH(t *testing.T) *address.AddressWitnessPubKeyHash {
	t.Helper()
	addr, err := address.NewAddressWitnessPubKeyHash(make([]byte, 20),
		&chaincfg.CairnParams)
	if err != nil {
		t.Fatal(err)
	}
	return addr
}

func mustP2TR(t *testing.T) *address.AddressTaproot {
	t.Helper()
	addr, err := address.NewAddressTaproot(make([]byte, 32),
		&chaincfg.CairnParams)
	if err != nil {
		t.Fatal(err)
	}
	return addr
}

// TestCairnOutputBoundaries pins the edges of the one carve-out the rule allows:
// a zero-value OP_RETURN of at most eighty bytes.
func TestCairnOutputBoundaries(t *testing.T) {
	t.Parallel()

	// 80 bytes of payload is the largest a nulldata output may carry.
	exact, err := txscript.NullDataScript(make([]byte, 80))
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckCairnOutputs(txWithOutput(exact, 0),
		&chaincfg.CairnParams); err != nil {
		t.Fatalf("80-byte zero-value OP_RETURN rejected: %v", err)
	}

	// One byte more needs OP_PUSHDATA1, and is a place to hide data.
	over := make([]byte, 0, 84)
	over = append(over, txscript.OP_RETURN, txscript.OP_PUSHDATA1, 81)
	over = append(over, make([]byte, 81)...)
	if err := CheckCairnOutputs(txWithOutput(over, 0),
		&chaincfg.CairnParams); err == nil {
		t.Fatal("81-byte OP_RETURN accepted")
	}

	// The carve-out is for data, not for value: a non-zero OP_RETURN would be
	// a coin nobody can spend, and the supply would not add up.
	if err := CheckCairnOutputs(txWithOutput(exact, 1_000),
		&chaincfg.CairnParams); err == nil {
		t.Fatal("OP_RETURN carrying value accepted")
	}

	// A witness version 2 program of the wrong length is not a hybrid program,
	// and must not be spendable under the v2 rule.
	short := []byte{txscript.OP_2, 20}
	short = append(short, make([]byte, 20)...)
	if err := CheckCairnOutputs(txWithOutput(short, 1_000),
		&chaincfg.CairnParams); err == nil {
		t.Fatal("20-byte witness v2 program accepted as an output type")
	}
}
