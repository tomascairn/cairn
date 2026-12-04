// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// pqwallet is the reference wallet for Cairn. It derives keys from a seed, prints
// addresses, and signs spends. It is deliberately small: a wallet that cannot be
// read in one sitting cannot be audited.
//
// Keys are indexed. Every output the wallet creates pays a program belonging to a
// fresh index, so spending one output does not publish the keys of any other. The
// caller keeps track of which index an output belongs to; -index names the one
// being spent and -change-index names the one that receives the remainder.
//
//	pqwallet keygen
//	pqwallet address -seed <hex> -index 0
//	pqwallet script  -seed <hex> -index 0
//	pqwallet sign    -seed <hex> -index 0 -prev <txid:vout> -value <pebbles> \
//	                 -script <hex> -to <address> -amount <pebbles> \
//	                 [-change-index <n>] [-fee <pebbles>]
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/chainhash/v2"
	"github.com/btcsuite/btcd/cmd/internal/cairnwallet"
	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/btcsuite/btcd/wire/v2"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "keygen":
		keygenCmd()
	case "address":
		addressCmd(os.Args[2:])
	case "script":
		scriptCmd(os.Args[2:])
	case "sign":
		signCmd(os.Args[2:])
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr,
		"usage: pqwallet keygen | address | script | sign   (see the source header)")
	os.Exit(2)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func hrp(network string) string {
	if network == "cairntest" {
		return chaincfg.CairnTestParams.Bech32HRPSegwit
	}
	return chaincfg.CairnParams.Bech32HRPSegwit
}

func keyFromFlags(seedHex string, index uint32) *cairnwallet.Key {
	seed, err := hex.DecodeString(seedHex)
	if err != nil {
		fail(err)
	}
	key, err := cairnwallet.Derive(seed, index)
	if err != nil {
		fail(err)
	}
	return key
}

func keygenCmd() {
	seed := make([]byte, 32)
	if _, err := rand.Read(seed); err != nil {
		fail(err)
	}
	key, err := cairnwallet.FromSeed(seed)
	if err != nil {
		fail(err)
	}
	addr, err := key.Address(chaincfg.CairnParams.Bech32HRPSegwit)
	if err != nil {
		fail(err)
	}
	fmt.Println("seed       :", hex.EncodeToString(seed))
	fmt.Println("index      : 0")
	fmt.Println("address    :", addr)
}

func addressCmd(args []string) {
	fs := flag.NewFlagSet("address", flag.ExitOnError)
	seedHex := fs.String("seed", "", "32-byte seed in hex")
	index := fs.Uint("index", 0, "key index")
	network := fs.String("network", "cairn", "cairn or cairntest")
	_ = fs.Parse(args)

	key := keyFromFlags(*seedHex, uint32(*index))
	addr, err := key.Address(hrp(*network))
	if err != nil {
		fail(err)
	}
	fmt.Println("address    :", addr)
}

func scriptCmd(args []string) {
	fs := flag.NewFlagSet("script", flag.ExitOnError)
	seedHex := fs.String("seed", "", "32-byte seed in hex")
	index := fs.Uint("index", 0, "key index")
	_ = fs.Parse(args)

	key := keyFromFlags(*seedHex, uint32(*index))
	script, err := key.Script()
	if err != nil {
		fail(err)
	}
	fmt.Println(hex.EncodeToString(script))
}

func signCmd(args []string) {
	fs := flag.NewFlagSet("sign", flag.ExitOnError)
	seedHex := fs.String("seed", "", "32-byte seed in hex")
	indexes := fs.String("index", "0",
		"index of the key that owns each input, comma separated")
	changeIndex := fs.Int("change-index", -1,
		"index that receives the change; defaults to the highest index plus one")
	prev := fs.String("prev", "",
		"previous outpoints as txid:vout, comma separated")
	values := fs.String("value", "",
		"value of each output being spent, in pebbles, comma separated")
	valuesCRN := fs.String("value-crn", "",
		"same, as decimal CRN copied from the node, comma separated; "+
			"prefer this, a float-to-pebble conversion can be a pebble off")
	to := fs.String("to", "", "destination address")
	amount := fs.Int64("amount", 0, "value to send in pebbles")
	sweep := fs.Bool("sweep", false,
		"send the whole of every input minus the fee to -to")
	fee := fs.Int64("fee", 10_000, "fee in pebbles")
	network := fs.String("network", "cairn", "cairn or cairntest")
	_ = fs.Parse(args)

	prevParts := splitList(*prev)
	valueParts := splitList(*values)
	crnParts := splitList(*valuesCRN)
	if len(crnParts) > 0 {
		if len(crnParts) != len(valueParts) && len(valueParts) > 0 {
			fail(fmt.Errorf("give -value or -value-crn, not both"))
		}
		valueParts = make([]string, len(crnParts))
		for i, c := range crnParts {
			pebbles, err := parseCRN(c)
			if err != nil {
				fail(fmt.Errorf("bad -value-crn %q: %w", c, err))
			}
			valueParts[i] = strconv.FormatInt(pebbles, 10)
		}
	}
	indexParts := splitList(*indexes)
	if len(prevParts) == 0 {
		fail(fmt.Errorf("give -prev txid:vout[,txid:vout]"))
	}
	if len(valueParts) != len(prevParts) || len(indexParts) != len(prevParts) {
		fail(fmt.Errorf("%d outpoints, %d values, %d indexes; they must match",
			len(prevParts), len(valueParts), len(indexParts)))
	}

	seed, err := hex.DecodeString(*seedHex)
	if err != nil {
		fail(err)
	}

	type input struct {
		outpoint wire.OutPoint
		value    int64
		key      *cairnwallet.Key
		script   []byte
	}
	inputs := make([]input, 0, len(prevParts))
	var total int64
	highest := uint32(0)

	for i, part := range prevParts {
		pp := strings.Split(part, ":")
		if len(pp) != 2 {
			fail(fmt.Errorf("bad -prev %q, want txid:vout", part))
		}
		hash, err := chainhash.NewHashFromStr(pp[0])
		if err != nil {
			fail(err)
		}
		vout, err := strconv.ParseUint(pp[1], 10, 32)
		if err != nil {
			fail(err)
		}
		value, err := strconv.ParseInt(valueParts[i], 10, 64)
		if err != nil {
			fail(err)
		}
		idx, err := strconv.ParseUint(indexParts[i], 10, 32)
		if err != nil {
			fail(err)
		}

		key, err := cairnwallet.Derive(seed, uint32(idx))
		if err != nil {
			fail(err)
		}
		script, err := key.Script()
		if err != nil {
			fail(err)
		}

		inputs = append(inputs, input{
			outpoint: wire.OutPoint{Hash: *hash, Index: uint32(vout)},
			value:    value,
			key:      key,
			script:   script,
		})
		total += value
		if uint32(idx) > highest {
			highest = uint32(idx)
		}
	}

	destScript, err := txscript.PayToHybridAddressScript(*to, hrp(*network))
	if err != nil {
		fail(err)
	}

	// Sending the whole of the inputs is a decision the caller has to make on
	// purpose. Without this check a payment meant to send part of an output
	// quietly sends all of it, and the coins are gone.
	if !*sweep && *amount == 0 {
		fail(fmt.Errorf("give -amount, or pass -sweep to send the whole of the inputs"))
	}

	send := *amount
	if *sweep {
		send = total - *fee
	}
	change := total - *fee - send
	if send <= 0 {
		fail(fmt.Errorf("nothing to send: %d pebbles", send))
	}
	if change < 0 {
		fail(fmt.Errorf("amount plus fee exceeds the inputs: %d + %d > %d",
			send, *fee, total))
	}

	var changeKey *cairnwallet.Key
	if change > 0 {
		ci := *changeIndex
		if ci < 0 {
			ci = int(highest) + 1
		}
		for _, in := range inputs {
			if uint32(ci) == in.key.Index {
				fail(fmt.Errorf("change index %d is one of the indexes being "+
					"spent; spending an output publishes its keys, so the "+
					"change must go to a different one", ci))
			}
		}
		changeKey, err = cairnwallet.Derive(seed, uint32(ci))
		if err != nil {
			fail(err)
		}
	}

	tx := wire.NewMsgTx(2)
	for _, in := range inputs {
		tx.AddTxIn(&wire.TxIn{PreviousOutPoint: in.outpoint})
	}
	tx.AddTxOut(&wire.TxOut{Value: send, PkScript: destScript})
	if changeKey != nil {
		changeScript, err := changeKey.Script()
		if err != nil {
			fail(err)
		}
		tx.AddTxOut(&wire.TxOut{Value: change, PkScript: changeScript})
	}

	for i, in := range inputs {
		if err := cairnwallet.SignHybrid(tx, i, in.script, in.value, in.key); err != nil {
			fail(err)
		}
		if err := cairnwallet.Verify(tx, i, in.script, in.value); err != nil {
			fail(fmt.Errorf("signed input %d failed verification: %w", i, err))
		}
	}

	var buf bytes.Buffer
	if err := tx.BtcEncode(&buf, wire.ProtocolVersion, wire.WitnessEncoding); err != nil {
		fail(err)
	}

	stripped := tx.SerializeSizeStripped()
	full := tx.SerializeSize()
	weight := stripped*4 + (full - stripped)
	vbytes := (weight + 3) / 4

	fmt.Println("txid       :", tx.TxHash().String())
	fmt.Printf("weight     : %d WU (%d vB)\n", weight, vbytes)
	fmt.Println("inputs     :", len(inputs), "totalling", total, "pebbles")
	fmt.Println("sent       :", send, "pebbles")
	fmt.Println("fee        :", *fee, "pebbles")
	if changeKey != nil {
		changeAddr, err := changeKey.Address(hrp(*network))
		if err != nil {
			fail(err)
		}
		fmt.Println("change     :", change, "pebbles to index", changeKey.Index)
		fmt.Println("changeaddr :", changeAddr)
	}
	fmt.Println("raw        :", hex.EncodeToString(buf.Bytes()))
}

// splitList turns "a, b ,c" into three trimmed parts, and "" into none.
func splitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := parts[:0]
	for _, p := range parts {
		out = append(out, strings.TrimSpace(p))
	}
	return out
}

// parseCRN turns a decimal amount of CRN into pebbles without going through a
// float. Values copied from a node's JSON are exact decimals, and converting
// them through float64 can land a pebble low, which makes the signature cover a
// different amount than the output being spent.
func parseCRN(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty amount")
	}
	whole, frac := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		whole, frac = s[:i], s[i+1:]
	}
	if len(frac) > 8 {
		return 0, fmt.Errorf("more than eight decimal places")
	}
	for len(frac) < 8 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, err
	}
	if w < 0 {
		return 0, fmt.Errorf("negative amount")
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, err
	}
	return w*100_000_000 + f, nil
}
