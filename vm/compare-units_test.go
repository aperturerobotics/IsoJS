package vm

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// TestCompareUnitsMatchesDecode builds random unit sequences from ASCII,
// other BMP units on both sides of the surrogate range, supplementary
// pairs, lone surrogates and U+10FFFF, encodes them as VM text, and checks
// CompareUnits against comparing the fully decoded units, for unrelated
// pairs and for pairs sharing a prefix. It also mixes in invalid bytes.
func TestCompareUnitsMatchesDecode(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	pick := [][]uint16{{'a'}, {'b'}, {'z'}, {0x7F}, {0xE9}, {0xD7FF}, {0xE000}, {0xE7FF}, {0xFFFD}, {0xFFFF},
		{0xD83D, 0xDE00}, {0xD83D, 0xDE01}, {0xDBFF, 0xDFFF}, {0xD83D}, {0xDE00}, {0xDBFF}}
	gen := func() []uint16 {
		var us []uint16
		for range rng.IntN(6) {
			us = append(us, pick[rng.IntN(len(pick))]...)
		}
		return us
	}
	for range 200000 {
		prefix := StringFromUnits(gen())
		a := prefix + StringFromUnits(gen())
		b := prefix + StringFromUnits(gen())
		if rng.IntN(10) == 0 {
			// An invalid byte decodes as U+FFFD, like a real one.
			a = prefix + []string{"\xff", "\xe9\x80", "\x80"}[rng.IntN(3)] + a[len(prefix):]
		}
		want := slices.Compare(UnitsOf(a), UnitsOf(b))
		if got := CompareUnits(a, b); got != want {
			t.Fatalf("CompareUnits(%q, %q) = %d, want %d", a, b, got, want)
		}
	}
}
