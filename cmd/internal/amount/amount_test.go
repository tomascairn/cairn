// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package amount

import (
	"encoding/json"
	"testing"
)

func TestParseExact(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"0", 0},
		{"1", 100_000_000},
		{"0.00000001", 1},
		{"49.99976191", 4_999_976_191},
		{"49.99964286", 4_999_964_286},
		{"50", 5_000_000_000},
		{"2.5", 250_000_000},
		{".5", 50_000_000},
		{"  1.25  ", 125_000_000},
		{"-1.25", -125_000_000},
		{"+3", 300_000_000},
		{"99999999.99999999", 9_999_999_999_999_999},
	}
	for _, c := range cases {
		got, err := Parse(c.in)
		if err != nil {
			t.Fatalf("Parse(%q): %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("Parse(%q) = %d, want %d", c.in, got, c.want)
		}
		if round, err := Parse(Format(got)); err != nil || round != got {
			t.Errorf("Format/Parse round trip of %q broke: %d -> %q -> %d (%v)",
				c.in, got, Format(got), round, err)
		}
	}
}

// TestParseRejectsBadInput is the guard that keeps a typo from becoming a
// payment: nine decimals, words, empty text and overflow all fail loudly.
func TestParseRejectsBadInput(t *testing.T) {
	bad := []string{
		"", " ", "abc", "1.2.3", "1,5", "0.000000001", "1e8",
		"99999999999999999999", "-", "+", "1.2x", "12 34",
	}
	for _, s := range bad {
		if got, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) = %d, want an error", s, got)
		}
	}
}

// TestFloat64TruncationLosesPebbles documents the bug this package exists to
// prevent. Reading an amount as float64 and scaling it to 1e-8 units with a
// truncating cast is one unit short for values as ordinary as 0.29, and the
// transaction that carries the wrong number is rejected for a reason that looks
// like a cryptography bug.
func TestFloat64TruncationLosesPebbles(t *testing.T) {
	values := []string{"0.29", "1.13", "2.675", "0.57", "49.99976191", "1.1"}
	lost := 0
	for _, text := range values {
		exact, err := Parse(text)
		if err != nil {
			t.Fatalf("Parse(%q): %v", text, err)
		}
		f, err := json.Number(text).Float64()
		if err != nil {
			t.Fatal(err)
		}
		viaFloat := int64(f * float64(PebblesPerCoin))
		if viaFloat != exact {
			lost++
			t.Logf("%s: float64 cast gives %d, exact is %d", text, viaFloat, exact)
		}
	}
	if lost == 0 {
		t.Fatal("no case lost a unit; the guard is not testing anything")
	}
}

func TestParseJSON(t *testing.T) {
	got, err := ParseJSON(json.Number("49.99976191"))
	if err != nil || got != 4_999_976_191 {
		t.Fatalf("ParseJSON = %d, %v", got, err)
	}
	if _, err := ParseJSON(json.Number("")); err == nil {
		t.Error("empty json number accepted")
	}
}

func TestFormat(t *testing.T) {
	cases := map[int64]string{
		0:                     "0",
		1:                     "0.00000001",
		100_000_000:           "1",
		4_999_976_191:         "49.99976191",
		250_000_000:           "2.5",
		-125_000_000:          "-1.25",
		9_999_999_999_999_999: "99999999.99999999",
	}
	for v, want := range cases {
		if got := Format(v); got != want {
			t.Errorf("Format(%d) = %q, want %q", v, got, want)
		}
	}
}
