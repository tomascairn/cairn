// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package txscript

import (
	"fmt"

	"github.com/btcsuite/btcd/address/v2/bech32"
)

// Hybrid addresses carry a witness version 2 program. Version 0 uses bech32 and
// every later version uses bech32m (BIP 350), so a v2 address and a v1 address
// can never be confused by a checksum accident.
//
//	cairn1z...     mainnet, version 2, 32-byte program
//	cairnrt1z...   development network

// EncodeHybridAddress returns the bech32m address for a witness program under the
// given human-readable part.
func EncodeHybridAddress(hrp string, program []byte) (string, error) {
	if len(program) != HybridProgramSize {
		return "", fmt.Errorf("program is %d bytes, want %d",
			len(program), HybridProgramSize)
	}

	// The bech32 data part is one 5-bit group holding the witness version,
	// followed by the program converted from bytes to 5-bit groups. The
	// version is prepended after the conversion, not before: prepending a
	// byte would shift every subsequent group and silently produce a
	// version 0 address.
	converted, err := bech32.ConvertBits(program, 8, 5, true)
	if err != nil {
		return "", err
	}
	data := make([]byte, 0, 1+len(converted))
	data = append(data, HybridWitnessVersion)
	data = append(data, converted...)
	return bech32.EncodeM(hrp, data)
}

// DecodeHybridAddress parses an address produced by EncodeHybridAddress and
// returns its witness program. The human-readable part must match, so a mainnet
// address cannot be pasted into a development wallet.
func DecodeHybridAddress(address, hrp string) ([]byte, error) {
	gotHRP, data, version, err := bech32.DecodeGeneric(address)
	if err != nil {
		return nil, err
	}
	if gotHRP != hrp {
		return nil, fmt.Errorf("address is for %q, this network uses %q",
			gotHRP, hrp)
	}
	if version != bech32.VersionM {
		return nil, fmt.Errorf("address uses the wrong bech32 checksum; " +
			"witness version 2 requires bech32m")
	}

	if len(data) == 0 {
		return nil, fmt.Errorf("address carries no witness version")
	}
	if int(data[0]) != HybridWitnessVersion {
		return nil, fmt.Errorf("address is witness version %d, want %d",
			data[0], HybridWitnessVersion)
	}

	program, err := bech32.ConvertBits(data[1:], 5, 8, false)
	if err != nil {
		return nil, err
	}
	if len(program) != HybridProgramSize {
		return nil, fmt.Errorf("program is %d bytes, want %d",
			len(program), HybridProgramSize)
	}
	return program, nil
}

// PayToHybridAddressScript converts an address straight into the output script a
// wallet would pay to.
func PayToHybridAddressScript(address, hrp string) ([]byte, error) {
	program, err := DecodeHybridAddress(address, hrp)
	if err != nil {
		return nil, err
	}
	script := make([]byte, 0, 2+len(program))
	script = append(script, OP_2, byte(len(program)))
	script = append(script, program...)
	return script, nil
}
