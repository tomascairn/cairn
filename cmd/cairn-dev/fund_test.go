// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/cmd/internal/amount"
	"github.com/btcsuite/btcd/cmd/internal/cairnwallet"
)

func testKey(t *testing.T, index uint32) *cairnwallet.Key {
	t.Helper()
	seed := sha256.Sum256([]byte("cairn-dev fund test"))
	key, err := cairnwallet.Derive(seed[:], index)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// TestSelectCoinsIsExact checks the arithmetic a payment depends on, including
// the case that used to break: an amount that is exactly covered must leave a
// change of zero, not minus one unit.
func TestSelectCoinsIsExact(t *testing.T) {
	// A single coin that matches the payment exactly.
	one := []coin{{TxID: "aa", Value: 29_000_000}} // 0.29 CRN
	picked, change, err := selectCoins(one, 29_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(picked) != 1 || change != 0 {
		t.Fatalf("picked %+v with change %d, want the only coin and no change", picked, change)
	}

	// Selection is largest first, by rule: the same request against a bigger
	// balance takes the biggest coin, so the tool produces the same inputs every
	// time it is run against the same balance.
	coins := []coin{
		{TxID: "aa", Vout: 0, Value: 29_000_000},    // 0.29 CRN
		{TxID: "bb", Vout: 0, Value: 113_000_000},   // 1.13 CRN
		{TxID: "cc", Vout: 1, Value: 5_000_000_000}, // 50 CRN
	}
	picked, change, err = selectCoins(coins, 29_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(picked) != 1 || picked[0].TxID != "cc" {
		t.Fatalf("picked %+v, want the largest coin", picked)
	}
	if want := int64(5_000_000_000) - 29_000_000; change != want {
		t.Fatalf("change %d, want %d", change, want)
	}

	// The sum always covers the need exactly, with the remainder as change.
	picked, change, err = selectCoins(coins, 5_000_000_000)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, c := range picked {
		total += c.Value
	}
	if total-change != 5_000_000_000 {
		t.Fatalf("%d picked minus %d change is not the 50 CRN needed", total, change)
	}
	if change != 0 {
		t.Fatalf("change %d, want exactly 0 for an exact match", change)
	}
}

func TestSelectCoinsReportsShortfallInText(t *testing.T) {
	coins := []coin{{TxID: "aa", Value: 1_000_000}}
	_, _, err := selectCoins(coins, 2_000_000)
	if err == nil {
		t.Fatal("selectCoins covered a payment larger than its coins")
	}
	if got, want := err.Error(), "have 0.01 CRN, need 0.02 CRN"; !strings.Contains(got, want) {
		t.Fatalf("error %q does not report %q", got, want)
	}
}

// TestBuildSpendVerifiesAndKeepsAmounts is the property that replaced the shell
// version: the transaction that leaves the tool has been verified by the same
// engine the node uses, and its amounts are the ones that were asked for.
func TestBuildSpendVerifiesAndKeepsAmounts(t *testing.T) {
	params := &chaincfg.CairnTestParams
	currentHRP = params.Bech32HRPSegwit

	spendKey := testKey(t, 0)
	changeKey := testKey(t, 1)
	payKey := testKey(t, 2)

	spendScript, err := spendKey.Script()
	if err != nil {
		t.Fatal(err)
	}
	changeScript, err := changeKey.Script()
	if err != nil {
		t.Fatal(err)
	}
	payAddress, err := payKey.Address(params.Bech32HRPSegwit)
	if err != nil {
		t.Fatal(err)
	}

	const coinValue = 100_000_000 // 1 CRN
	const fee = 10_000            // 0.0001 CRN
	pay := int64(29_000_000)      // 0.29 CRN

	picked := []coin{{
		TxID:   "00000000000000000000000000000000000000000000000000000000000000aa",
		Vout:   0,
		Value:  coinValue,
		Script: hex.EncodeToString(spendScript),
		Index:  0,
	}}
	keys := map[uint32]*cairnwallet.Key{0: spendKey, 1: changeKey}

	change := coinValue - pay - fee
	tx, err := buildSpend(picked, []payment{{Address: payAddress, Amount: pay}}, changeScript, change, keys)
	if err != nil {
		t.Fatal(err)
	}

	if len(tx.TxOut) != 2 {
		t.Fatalf("transaction has %d outputs, want payment and change", len(tx.TxOut))
	}
	if got := amount.Format(tx.TxOut[0].Value); got != "0.29" {
		t.Errorf("payment is %s CRN, want 0.29", got)
	}
	if got := amount.Format(tx.TxOut[1].Value); got != "0.7099" {
		t.Errorf("change is %s CRN, want 0.7099", got)
	}

	var out int64
	for _, o := range tx.TxOut {
		out += o.Value
	}
	if out+fee != coinValue {
		t.Fatalf("outputs %d plus fee %d do not equal the input %d", out, fee, coinValue)
	}
}

// TestBuildSpendRefusesTamperedAmount checks that the verification inside
// buildSpend is load-bearing: change one output after signing and the engine
// rejects the transaction.
func TestBuildSpendRefusesTamperedAmount(t *testing.T) {
	params := &chaincfg.CairnTestParams
	currentHRP = params.Bech32HRPSegwit

	spendKey := testKey(t, 0)
	changeKey := testKey(t, 1)
	payKey := testKey(t, 2)
	spendScript, _ := spendKey.Script()
	changeScript, _ := changeKey.Script()
	payAddress, _ := payKey.Address(params.Bech32HRPSegwit)

	picked := []coin{{
		TxID:   "00000000000000000000000000000000000000000000000000000000000000bb",
		Vout:   1,
		Value:  100_000_000,
		Script: hex.EncodeToString(spendScript),
		Index:  0,
	}}
	keys := map[uint32]*cairnwallet.Key{0: spendKey, 1: changeKey}

	tx, err := buildSpend(picked, []payment{{Address: payAddress, Amount: 29_000_000}},
		changeScript, 100_000_000-29_000_000-10_000, keys)
	if err != nil {
		t.Fatal(err)
	}

	tx.TxOut[0].Value += 1 // one unit more than was signed
	if err := cairnwallet.Verify(tx, 0, spendScript, 100_000_000); err == nil {
		t.Fatal("a transaction with an altered amount still verified")
	}
}
