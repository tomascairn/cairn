// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// cairn-dev is the developer tool the shell scripts used to be.
//
// Every operation that touches money, bytes or byte order lives here, in Go,
// with types and tests, because the same operations written as shell one-liners
// fail in ways that do not look like arithmetic: an amount read as a float ends
// up one unit short, a hash read in display order verifies against nothing, and
// a receipt assembled with string interpolation carries no payload at all.
//
// Subcommands:
//
//	fund            pay exact amounts from a seed key to addresses
//	sizes           print what a hybrid spend costs in bytes
//	forge-receipt   build a Merkle receipt over a batch of files, offline
package main

import (
	"fmt"
	"os"

	"github.com/btcsuite/btcd/chaincfg/v2"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "fund":
		cmdFund(os.Args[2:])
	case "sizes":
		cmdSizes(os.Args[2:])
	case "forge-receipt":
		cmdForgeReceipt(os.Args[2:])
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "cairn-dev: unknown subcommand %q\n\n", os.Args[1])
		usage()
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `cairn-dev - developer tool for the Cairn chain

  fund            pay exact amounts from a seed key to addresses
  sizes           print what a hybrid spend costs in bytes
  forge-receipt   build a Merkle receipt over a batch of files, offline

Run a subcommand with -h for its flags. Amounts are parsed as decimal text and
never as floats, so 0.29 CRN is 29000000 units, not 28999999.
`)
	os.Exit(2)
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "cairn-dev: %v\n", err)
	os.Exit(1)
}

func netParams(name string) *chaincfg.Params {
	switch name {
	case "cairn":
		return &chaincfg.CairnParams
	case "cairntest", "":
		return &chaincfg.CairnTestParams
	default:
		fatal(fmt.Errorf("unknown network %q (want cairn or cairntest)", name))
		return nil
	}
}
