// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import "testing"

// TestOneInOneOutIs1438 is the number the README and the paper quote. If a
// change to the witness layout moves it, this test is where that shows up.
func TestOneInOneOutIs1438(t *testing.T) {
	tx, err := buildShape(shape{In: 1, Out: 1})
	if err != nil {
		t.Fatal(err)
	}
	base, total, weight, vsize, ecSig := sizeOf(tx)

	if got, want := weight, base*3+total; got != want {
		t.Fatalf("weight %d does not equal base*3+total = %d", got, want)
	}
	if got, want := vsize, (weight+3)/4; got != want {
		t.Fatalf("vsize %d is not weight rounded up = %d", got, want)
	}
	// A 71-byte DER signature is the common case and the one the quoted number
	// describes; 70 and 72 move the transaction by a byte either way.
	if ecSig == 71 && vsize != 1438 {
		t.Fatalf("one-in one-out with a %d-byte ECDSA signature is %d vB, want 1438",
			ecSig, vsize)
	}
	if vsize < 1436 || vsize > 1440 {
		t.Fatalf("one-in one-out is %d vB, outside the range a DER signature can produce", vsize)
	}
}

// TestShapeGrowsWithInputs checks the marginal cost of an input, which is what a
// fee estimate is built from.
func TestShapeGrowsWithInputs(t *testing.T) {
	one, err := buildShape(shape{In: 1, Out: 1})
	if err != nil {
		t.Fatal(err)
	}
	two, err := buildShape(shape{In: 2, Out: 1})
	if err != nil {
		t.Fatal(err)
	}
	_, _, w1, v1, _ := sizeOf(one)
	_, _, w2, v2, _ := sizeOf(two)

	if w2 <= w1 {
		t.Fatalf("two inputs weigh %d, one input weighs %d", w2, w1)
	}
	// A second input costs about one input's witness, roughly 1,380 vB. Guard the
	// order of magnitude so a change that silently drops witness data fails here.
	if delta := v2 - v1; delta < 1300 || delta > 1450 {
		t.Fatalf("a second input adds %d vB, want about 1380", delta)
	}
}

func TestParseShape(t *testing.T) {
	good := map[string]shape{"1:1": {1, 1}, "3:2": {3, 2}}
	for text, want := range good {
		got, err := parseShape(text)
		if err != nil {
			t.Fatalf("parseShape(%q): %v", text, err)
		}
		if got != want {
			t.Errorf("parseShape(%q) = %+v, want %+v", text, got, want)
		}
	}
	for _, bad := range []string{"", "1", "0:1", "1:0", "a:b", "1:1:1"} {
		if _, err := parseShape(bad); err == nil {
			t.Errorf("parseShape(%q) accepted a bad shape", bad)
		}
	}
}
