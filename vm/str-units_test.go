package vm

import (
	"math/rand/v2"
	"testing"
	"unsafe"
)

// TestStringUnitInfoMatchesDecode allocates flat strings and ropes of
// ASCII, other BMP text, surrogate pairs and lone surrogates, and checks
// the cached length, ASCII form and every unit against a full decode, both
// on the first read and on a cached one, and for a rope read before it is
// flattened.
func TestStringUnitInfoMatchesDecode(t *testing.T) {
	v := NewDefault()
	rng := rand.New(rand.NewPCG(13, 14))
	pick := [][]uint16{{'a'}, {'Z'}, {0xE9}, {0x4E2D}, {0xD83D, 0xDE00}, {0xD800}, {0xDFFF}}
	gen := func() string {
		var us []uint16
		for range rng.IntN(40) {
			us = append(us, pick[rng.IntN(len(pick))]...)
		}
		return StringFromUnits(us)
	}
	for trial := range 2000 {
		id := v.StringVal(gen()).Str
		if trial%2 == 1 {
			id = v.Atoms.ConcatPair(id, v.StringVal(gen()+gen()).Str)
		}
		for range 2 {
			n, ascii := v.Atoms.unitInfo(id)
			s := v.Atoms.Get(id)
			want := UnitsOf(s)
			if n != len(want) || ascii != (len(want) == len(s)) {
				t.Fatalf("%q: length %d ascii %v, want %d", s, n, ascii, len(want))
			}
			for i := -1; i <= n; i++ {
				u, ok := v.Atoms.UnitAt(id, i)
				if inRange := i >= 0 && i < n; ok != inRange || ok && u != want[i] {
					t.Fatalf("%q unit %d: %x %v", s, i, u, ok)
				}
			}
		}
	}

	// The cache fills the entry's padding rather than growing it.
	if size := unsafe.Sizeof(StrEntry{}); size != 40 {
		t.Fatalf("StrEntry is %d bytes, want 40", size)
	}
}
