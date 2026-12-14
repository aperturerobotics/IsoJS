package strings_test

import (
	"slices"
	"testing"

	psstrings "github.com/aperturerobotics/isojs/strings"
)

func TestCarriersRoundTripCodeUnits(t *testing.T) {
	// Well-formed, lone-surrogate and U+10FFFF unit slices must round-trip.
	cases := [][]uint16{
		{0x61, 0xD800, 0x62},
		{0xDC00, 0xD800},
		{0xD83D, 0xDE00},
		{0xDBFF, 0xDFFF, 0xD800},
		{0xDBFF, 0xDFFF},
		{},
	}
	for _, units := range cases {
		if got := psstrings.UnitsOf(psstrings.FromUnits(units)); !slices.Equal(got, units) {
			t.Errorf("UnitsOf(FromUnits(%x)) = %x", units, got)
		}
	}
	if psstrings.HasMark(psstrings.FromUnits([]uint16{0xD83D, 0xDE00})) {
		t.Errorf("a paired emoji needs no carrier")
	}
	if !psstrings.HasMark(psstrings.FromUnits([]uint16{0xDBFF, 0xDFFF})) {
		t.Errorf("U+10FFFF must be escaped with Mark")
	}
}
