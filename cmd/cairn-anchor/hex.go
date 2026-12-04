// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import "encoding/hex"

// The receipt format writes hashes and payloads as lowercase hex. Encoding is a
// formatting choice of this tool, not a rule of the tree, so it stays here
// rather than in the merkle package.
func hexEncode(b []byte) string { return hex.EncodeToString(b) }

func hexDecode(s string) ([]byte, error) { return hex.DecodeString(s) }
