// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// addrgen prints a fresh Cairn address and its private key.
//
// It performs the key-to-address step used by every Bitcoin-family chain:
//
//	random private key -> compressed public key -> HASH160 -> network prefix -> Base58Check
package main

import (
	"encoding/hex"
	"fmt"
	"os"

	"github.com/btcsuite/btcd/address/v2"
	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/chaincfg/v2"
)

func main() {
	key, err := btcec.NewPrivateKey()
	if err != nil {
		panic(err)
	}
	params := &chaincfg.CairnParams
	if len(os.Args) > 1 && os.Args[1] == "-cairntest" {
		params = &chaincfg.CairnTestParams
	}
	pub := key.PubKey().SerializeCompressed()
	addr, err := address.NewAddressPubKeyHash(address.Hash160(pub), params)
	if err != nil {
		panic(err)
	}
	fmt.Println("network    :", params.Name)
	fmt.Println("address    :", addr.EncodeAddress())
	fmt.Println("public key :", hex.EncodeToString(pub))
	fmt.Println("private key:", hex.EncodeToString(key.Serialize()))
}
