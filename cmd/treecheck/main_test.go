// Copyright (c) 2026 The Cairn developers
// Use of this source code is governed by an ISC license.

package main

import "testing"

// TestIsCJK pins the ranges the scanner treats as prose. A false negative here
// means a Chinese file ships; a false positive means every English file fails.
// The runes are written as escapes so this file does not trip its own check.
func TestIsCJK(t *testing.T) {
	for _, r := range []rune{'\u4e2d', '\u6587', '\u306e', '\ud55c', '\u8c48'} {
		if !isCJK(r) {
			t.Errorf("isCJK(%U) = false, want true", r)
		}
	}
	for _, r := range []rune{'a', 'Z', '0', ' ', '\u00e9', '\u2014', '\u20ac'} {
		if isCJK(r) {
			t.Errorf("isCJK(%U) = true, want false", r)
		}
	}
}

// TestMirrorNeedlesAreDomains guards the shape of what the scanner looks for:
// every needle is a dot-separated host, assembled at run time so this package
// never contains one verbatim.
func TestMirrorNeedlesAreDomains(t *testing.T) {
	for _, n := range mirrorNeedles() {
		if len(n) < 6 || !containsDot(n) {
			t.Errorf("needle %q is not a plausible host name", n)
		}
	}
}

func containsDot(s string) bool {
	for _, r := range s {
		if r == '.' {
			return true
		}
	}
	return false
}
