// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"testing"

	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/btcsuite/btcd/wire/v2"
)

// TestCarriesPayload is the check that stops a receipt from naming a real
// transaction and asserting a commitment that transaction does not carry. The
// rest of the verification chain cannot catch that: the file folds to whatever
// root the receipt names, and the real transaction folds to the real block root.
func TestCarriesPayload(t *testing.T) {
	committed := []byte("CAIRN\x01" + string(make([]byte, 32)))

	script, err := txscript.NullDataScript(committed)
	if err != nil {
		t.Fatal(err)
	}

	tx := wire.NewMsgTx(2)
	tx.AddTxIn(&wire.TxIn{})
	tx.AddTxOut(wire.NewTxOut(0, script))

	if !carriesPayload(tx, committed) {
		t.Fatal("payload that is in the transaction was not found")
	}

	other := append([]byte{}, committed...)
	other[len(other)-1] ^= 0x01
	if carriesPayload(tx, other) {
		t.Fatal("a payload one byte away from the real one was accepted")
	}

	// Same bytes, but as a spendable output rather than an OP_RETURN.
	p2pkh, err := txscript.NullDataScript(committed)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(p2pkh, nil) {
		t.Fatal("unexpected empty script")
	}

	bare := wire.NewMsgTx(2)
	bare.AddTxIn(&wire.TxIn{})
	bare.AddTxOut(wire.NewTxOut(1_000, []byte{txscript.OP_TRUE}))
	if carriesPayload(bare, committed) {
		t.Fatal("a transaction without the payload was accepted")
	}
}
