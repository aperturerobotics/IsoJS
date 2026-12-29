package vm

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// TestExtendKeepsEveryText grows strings by += while reading them, as a
// loop that indexes its string each round does, with pieces of ASCII,
// other BMP text, surrogate pairs and lone surrogates, sometimes branching
// two strings from one prefix or appending a rope. Every string made keeps
// its text and length, checked against a plain Go join after the run, and
// a quarter of the joins, those onto the string just read with a piece
// free of surrogate marks, extend the buffer instead of making
// a rope. A clone and its source, growing one string with spare room,
// each see only their own append.
func TestExtendKeepsEveryText(t *testing.T) {
	v := NewDefault()
	rng := rand.New(rand.NewPCG(21, 22))
	pick := [][]uint16{{'a'}, {'b'}, {0xE9}, {0x4E2D}, {0xD83D, 0xDE00}, {0xD800}, {0xDC00}}
	gen := func() string {
		var us []uint16
		for range 1 + rng.IntN(4) {
			us = append(us, pick[rng.IntN(len(pick))]...)
		}
		return StringFromUnits(us)
	}

	// Grow chains, recording each string's expected units.
	type made struct {
		id    StrID
		units []uint16
	}
	var all []made
	extended := 0
	for range 20 {
		cur := v.StringVal(strings.Repeat("x", 40)).Str()
		want := UnitsOf(v.Atoms.Get(cur))
		for round := range 200 {
			piece := v.StringVal(gen()).Str()
			if rng.IntN(10) == 0 {
				piece = v.Atoms.ConcatPair(piece, v.StringVal(strings.Repeat("r", 40)).Str())
			}
			pieceUnits := UnitsOf(v.Atoms.Get(piece))
			before := v.Atoms.Len()
			next := v.Atoms.ConcatPair(cur, piece)
			if v.Atoms.Len() > before && !v.Atoms.bufs.At(int(next)).isRope() {
				extended++
			}
			nextUnits := append(append([]uint16(nil), want...), pieceUnits...)
			all = append(all, made{next, nextUnits})
			if rng.IntN(5) != 0 || round == 0 {
				// Read the text, flattening a rope.
				if n := len(UnitsOf(v.Atoms.Get(next))); n != len(nextUnits) || v.Atoms.UnitCount(next) != n {
					t.Fatalf("round %d: length %d, want %d", round, n, len(nextUnits))
				}
			}
			if rng.IntN(8) != 0 {
				cur, want = next, nextUnits
			}
		}
	}
	for _, m := range all {
		if got, want := v.Atoms.Get(m.id), StringFromUnits(m.units); got != want {
			t.Fatalf("string %d is %q, want %q", m.id, got, want)
		}
		if n := v.Atoms.UnitCount(m.id); n != len(m.units) {
			t.Fatalf("string %d length %d, want %d", m.id, n, len(m.units))
		}
	}
	if extended < len(all)/4 {
		t.Fatalf("%d of %d joins extended in place, want at least a quarter", extended, len(all))
	}

	// A clone and its source each grow their copy of a string extended once,
	// so its buffer has spare room both could write.
	base := v.Atoms.ConcatPair(v.StringVal(strings.Repeat("x", 40)).Str(), v.StringVal(strings.Repeat("y", 40)).Str())
	v.Atoms.Get(base)
	grown := v.Atoms.ConcatPair(base, v.StringVal("z").Str())
	clone := v.Atoms.clone()
	a := v.Atoms.ConcatPair(grown, v.StringVal("A").Str())
	b := clone.ConcatPair(grown, clone.Alloc("B"))
	if want := strings.Repeat("x", 40) + strings.Repeat("y", 40) + "z"; v.Atoms.Get(a) != want+"A" || clone.Get(b) != want+"B" {
		t.Fatalf("clone and source share an extensible buffer: %q %q", v.Atoms.Get(a), clone.Get(b))
	}
}

// TestAddValuesJoinsStringsWithoutFlattening checks that + on two long
// strings, taken by the generic path a fused local operand form falls back
// to, joins them as ConcatPair does instead of copying both texts. A loop
// that appends through this path then stays linear in its total length.
func TestAddValuesJoinsStringsWithoutFlattening(t *testing.T) {
	v := NewDefault()
	a := v.StringVal(strings.Repeat("a", 4*shortTextMax))
	b := v.StringVal(strings.Repeat("b", 4*shortTextMax))
	sum, thrown := v.addValues(a, b)
	if thrown != nil {
		t.Fatalf("addValues threw %v", *thrown)
	}
	if !v.Atoms.bufs.At(int(sum.Str())).isRope() {
		t.Fatal("addValues flattened two long strings instead of joining them")
	}
	if got, want := v.Atoms.Get(sum.Str()), strings.Repeat("a", 4*shortTextMax)+strings.Repeat("b", 4*shortTextMax); got != want {
		t.Fatalf("joined text has length %d, want %d", len(got), len(want))
	}
}
