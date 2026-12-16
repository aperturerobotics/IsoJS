package strbuiltin

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// TestUnitsRoundTrips builds random unit sequences, ASCII runs mixed with
// other BMP units, surrogate pairs and lone surrogates at any position,
// encodes them as WTF-8 and checks that units decodes the same sequence,
// so the ASCII prefix loop and the per-unit ASCII branch agree with the
// general decoder.
func TestUnitsRoundTrips(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 10))
	pick := [][]uint16{{'a'}, {'z', '0'}, {0x7F}, {0x80}, {0xE9}, {0x4E2D}, {0xFFFF}, {0xD83D, 0xDE00}, {0xD83D}, {0xDE00}}
	for range 3000 {
		var us []uint16
		for range rng.IntN(20) {
			us = append(us, pick[rng.IntN(len(pick))]...)
		}
		if got := units(fromUnits(us)); !slices.Equal(got, us) && !(len(got) == 0 && len(us) == 0) {
			t.Fatalf("units(fromUnits(%x)) = %x", us, got)
		}
	}
}
