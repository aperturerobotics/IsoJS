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
		id := v.StringVal(gen()).Str()
		if trial%2 == 1 {
			id = v.Atoms.ConcatPair(id, v.StringVal(gen()+gen()).Str())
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

	// StrEntry packs ByteLen and flags into 32 bytes (power of two).
	if size := unsafe.Sizeof(StrEntry{}); size != 32 {
		t.Fatalf("StrEntry is %d bytes, want 32", size)
	}
}

// TestRopeCarriesUnitInfo builds random concatenation trees over pieces of
// ASCII, other BMP text, pairs and lone surrogates, some measured first and
// some not, so lone halves meet at joins, and checks that a rope carrying a
// length reports the length and ASCII form a fresh decode of its flattened
// text gives, and that carrying one never flattens an operand rope.
func TestRopeCarriesUnitInfo(t *testing.T) {
	v := NewDefault()
	rng := rand.New(rand.NewPCG(15, 16))
	pick := [][]uint16{{'a'}, {'Z', 'q'}, {0xE9}, {0x4E2D}, {0xD83D, 0xDE00}, {0xD83D}, {0xDE00}}
	carriedRopes := 0
	gen := func() StrID {
		var us []uint16
		for range 1 + rng.IntN(30) {
			us = append(us, pick[rng.IntN(len(pick))]...)
		}
		return v.StringVal(StringFromUnits(us)).Str()
	}
	for range 300 {
		ids := []StrID{gen(), gen()}
		for range 30 {
			a, b := ids[rng.IntN(len(ids))], gen()
			if rng.IntN(3) == 0 {
				b = ids[rng.IntN(len(ids))]
			}
			if rng.IntN(2) == 0 {
				a, b = b, a
			}
			if rng.IntN(4) == 0 {
				v.Atoms.UnitCount(b)
			}
			ropeA := v.Atoms.bufs.At(int(a)).isRope()
			id := v.Atoms.ConcatPair(a, b)
			if ropeA && !v.Atoms.bufs.At(int(a)).isRope() {
				t.Fatalf("concatenation flattened its left operand")
			}
			ids = append(ids, id)
		}
		for _, id := range ids {
			e := v.Atoms.bufs.At(int(id))
			carried, ascii, rope := e.units(), e.isASCII(), e.isRope()
			s := v.Atoms.Get(id)
			want := len(UnitsOf(s))
			if carried != 0 && (int(carried-1) != want || ascii != (want == len(s))) {
				t.Fatalf("%q: carried length %d ascii %v, want %d", s, carried-1, ascii, want)
			}
			if carried != 0 && rope {
				carriedRopes++
			}
		}
	}

	// Most joins are ropes over measured operands, so many carry a length.
	if carriedRopes < 1000 {
		t.Fatalf("%d ropes carried a length, want at least 1000", carriedRopes)
	}
}

// TestUnitLenAfterASCIIPrefix checks UnitLen against a full decode for
// every ASCII prefix length up to past two words followed by other BMP
// text, a pair, a lone surrogate or nothing, so the word scan stops at the
// right byte whatever its alignment.
func TestUnitLenAfterASCIIPrefix(t *testing.T) {
	tails := [][]uint16{nil, {0xE9}, {0x4E2D, 'x'}, {0xD83D, 0xDE00}, {0xD800, 'y'}}
	for n := range 20 {
		for _, tail := range tails {
			us := make([]uint16, n, n+len(tail))
			for i := range us {
				us[i] = 'a' + uint16(i%26)
			}
			s := StringFromUnits(append(us, tail...))
			if got, want := UnitLen(s), len(UnitsOf(s)); got != want {
				t.Fatalf("%q: UnitLen %d, want %d", s, got, want)
			}
		}
	}
}
