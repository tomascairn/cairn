// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// Package amount converts between written amounts and the integer the chain
// counts in.
//
// The chain stores money as an int64 number of 1e-8 units, the way Bitcoin
// does. Every value that arrives from a user or from JSON-RPC arrives as text,
// and any conversion that passes through float64 loses the last digits:
// 49.99976191 becomes 4999976190 pebbles instead of 4999976191, and a signature
// over the wrong number fails for a reason that looks like a cryptography bug.
// So amounts are parsed as decimal text and never as a float.
package amount

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// PebblesPerCoin is the number of 1e-8 units in one CRN.
const PebblesPerCoin int64 = 100_000_000

// Decimals is the number of decimal places an amount may carry.
const Decimals = 8

// Parse converts written decimal text such as "49.99976191" or "3" into
// pebbles. It accepts an optional sign, refuses more than eight decimal places
// rather than rounding, and refuses values that do not fit in an int64.
func Parse(s string) (int64, error) {
	t := strings.TrimSpace(s)
	if t == "" {
		return 0, fmt.Errorf("empty amount")
	}

	neg := false
	switch t[0] {
	case '-':
		neg = true
		t = t[1:]
	case '+':
		t = t[1:]
	}
	if t == "" {
		return 0, fmt.Errorf("amount has a sign and nothing else")
	}

	whole, frac := t, ""
	if i := strings.IndexByte(t, '.'); i >= 0 {
		whole, frac = t[:i], t[i+1:]
	}
	if whole == "" {
		whole = "0"
	}
	if len(frac) > Decimals {
		return 0, fmt.Errorf("amount %q has %d decimal places, the chain counts %d",
			s, len(frac), Decimals)
	}
	if !allDigits(whole) || !allDigits(frac) {
		return 0, fmt.Errorf("amount %q is not a decimal number", s)
	}

	// Whole part: at most 92_233_720_368 coins fit, so reject early on length
	// rather than relying on overflow after the multiplication.
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("amount %q is out of range", s)
	}
	if w > (1<<63-1)/PebblesPerCoin {
		return 0, fmt.Errorf("amount %q is out of range", s)
	}

	f := int64(0)
	if frac != "" {
		padded := frac + strings.Repeat("0", Decimals-len(frac))
		f, err = strconv.ParseInt(padded, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("amount %q is out of range", s)
		}
	}

	total := w*PebblesPerCoin + f
	if neg {
		total = -total
	}
	return total, nil
}

// ParseJSON converts a JSON-RPC number, which json.Number keeps as text, into
// pebbles. It is the only safe way to read a "value" field from the node.
func ParseJSON(n json.Number) (int64, error) {
	if n == "" {
		return 0, fmt.Errorf("missing amount")
	}
	return Parse(string(n))
}

// Format renders pebbles as an amount with at most eight decimals and no
// trailing zeros, e.g. 4999976191 -> "49.99976191" and 100000000 -> "1".
func Format(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	whole := v / PebblesPerCoin
	frac := v % PebblesPerCoin

	out := strconv.FormatInt(whole, 10)
	if frac != 0 {
		digits := fmt.Sprintf("%08d", frac)
		out += "." + strings.TrimRight(digits, "0")
	}
	if neg {
		out = "-" + out
	}
	return out
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
