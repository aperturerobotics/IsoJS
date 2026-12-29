package vm

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// TestSnapStringsRoundTrip checks that the snapshot string table keeps every
// entry's text at its StrID, stores overlapping text once, and leaves ropes
// as ropes in both the saved and the restored table.
func TestSnapStringsRoundTrip(t *testing.T) {
	// Mix whole texts, overlapping slices, an empty string, a rope of ropes,
	// and a rope joining a lone high surrogate to a lone low one.
	st := NewStrings()
	base := strings.Repeat("0123456789", 100)
	whole := st.Alloc(base)
	st.Alloc(base[:400])
	st.Alloc(base[300:700])
	st.Alloc("")
	st.Alloc(strings.Clone(base))
	left := st.ConcatPair(whole, whole)
	rope := st.ConcatPair(left, whole)
	hi := st.Alloc(strings.Repeat("x", 40) + EncodeLoneSurrogate(0xD83D))
	lo := st.Alloc(EncodeLoneSurrogate(0xDE00) + strings.Repeat("y", 40))
	pair := st.ConcatPair(hi, lo)

	// Overlapping slices of base take one chunk; its clone takes another.
	all := func(StrID) bool { return true }
	snap := encodeSnapStrings(&st, all)
	total := 0
	for _, c := range snap.Chunks {
		if len(c) == len(base) {
			total++
		}
	}
	if total != 2 {
		t.Errorf("%d chunks hold the base text, want 2", total)
	}
	for _, id := range []StrID{left, rope, pair} {
		if !st.bufs.At(int(id)).isRope() {
			t.Errorf("saving flattened rope %d", id)
		}
	}

	// Every string reads the same after a decode, ropes still unflattened.
	var got Strings
	if err := snap.decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Len() != st.Len() || !got.bufs.At(int(rope)).isRope() {
		t.Fatalf("decoded %d strings, rope %v", got.Len(), got.bufs.At(int(rope)).isRope())
	}
	for i := range st.Len() {
		if a, b := st.Get(StrID(i)), got.Get(StrID(i)); a != b {
			t.Errorf("string %d = %q, want %q", i, b, a)
		}
	}

	// A table that names text outside itself is refused.
	snap.Len[whole] = uint(len(base) + 1)
	if err := snap.decode(new(Strings)); err == nil {
		t.Error("decoded a string longer than its chunk")
	}
}

// TestSnapStringsFreesDeadSlots checks that a decoded table shares the chunks
// that hold no string, hands out its other free slots before it grows, and
// keeps both properties in a clone.
func TestSnapStringsFreesDeadSlots(t *testing.T) {
	// Keep the first string, and one 40 chunks later.
	var st Strings
	for i := range 40*chunkLen + 10 {
		st.Alloc("string " + strconv.Itoa(i))
	}
	far := StrID(40*chunkLen + 3)
	snap := encodeSnapStrings(&st, func(id StrID) bool { return id == 0 || id == far })
	var got Strings
	if err := snap.decode(&got); err != nil {
		t.Fatal(err)
	}
	clone := got.clone()

	for name, tbl := range map[string]*Strings{"decoded": &got, "clone": &clone} {
		// The table ends at the last kept string and counts only the two.
		if tbl.Len() != int(far)+1 || tbl.Live() != 2 || tbl.holes != 39*chunkLen {
			t.Fatalf("%s: %d slots, %d live, %d in holes", name, tbl.Len(), tbl.Live(), tbl.holes)
		}

		// Fill the free slots and two chunks past the end.
		free := len(tbl.free)
		ids := make(map[StrID]string)
		for i := range free + 2*chunkLen {
			text := name + strconv.Itoa(i)
			id := tbl.Alloc(text)
			if _, dup := ids[id]; dup || id == 0 || id == far || tbl.inHole(int(id)) {
				t.Fatalf("%s: slot %d handed out while in use", name, id)
			}
			ids[id] = text
		}
		if tbl.Len() != int(far)+1+2*chunkLen {
			t.Errorf("%s: grew to %d slots with free ones left", name, tbl.Len())
		}
		for id, text := range ids {
			if tbl.Get(id) != text {
				t.Errorf("%s: string %d = %q, want %q", name, id, tbl.Get(id), text)
			}
		}
		if tbl.Get(0) != "string 0" || tbl.Get(far) != "string "+strconv.Itoa(int(far)) {
			t.Errorf("%s: kept strings changed", name)
		}
	}
	for _, e := range got.hole {
		if e != (StrEntry{}) {
			t.Fatal("a hole was written to")
		}
	}
}

// TestSnapStringsRefusesBadRopes checks that a decode refuses a corrupt rope,
// which would otherwise panic or never return on its first read, and accepts
// a rope whose halves have higher IDs, as one in a swept slot can.
func TestSnapStringsRefusesBadRopes(t *testing.T) {
	// Strings 0 to 2 are ropes over the 40 bytes of string 3.
	table := func(ropes ...snapRope) snapStrings {
		return snapStrings{
			Slots: 4, Chunks: []string{strings.Repeat("a", 40)},
			IDs: []StrID{3}, Chunk: []uint{1}, Off: []uint{0}, Len: []uint{40},
			Ropes: ropes,
		}
	}

	// Higher halves decode and read whole.
	ok := table(snapRope{ID: 0, Left: 1, Right: 2}, snapRope{ID: 1, Left: 2, Right: 3}, snapRope{ID: 2, Left: 3, Right: 3})
	var st Strings
	if err := ok.decode(&st); err != nil {
		t.Fatal(err)
	}
	if got := len(st.Get(0)); got != 200 {
		t.Errorf("rope reads %d bytes, want 200", got)
	}

	// Cycles, halves outside the table and empty ropes do not.
	for name, bad := range map[string]snapStrings{
		"itself":       table(snapRope{ID: 0, Left: 0, Right: 3}),
		"cycle":        table(snapRope{ID: 0, Left: 1, Right: 3}, snapRope{ID: 1, Left: 3, Right: 2}, snapRope{ID: 2, Left: 0, Right: 3}),
		"out of range": table(snapRope{ID: 0, Left: 3, Right: 4}),
		"far out":      table(snapRope{ID: 0, Left: math.MaxUint32, Right: 3}),
		"empty":        table(snapRope{ID: 0, Left: 1, Right: 2}),
	} {
		if err := bad.decode(new(Strings)); err == nil {
			t.Errorf("%s: decoded", name)
		}
	}

	// Neither does a chain that doubles past the longest string.
	long := snapStrings{Slots: 80, Chunks: []string{"ab"}, IDs: []StrID{0}, Chunk: []uint{1}, Off: []uint{0}, Len: []uint{2}}
	for i := StrID(1); i < 80; i++ {
		long.Ropes = append(long.Ropes, snapRope{ID: i, Left: i - 1, Right: i - 1})
	}
	if err := long.decode(new(Strings)); err == nil {
		t.Error("decoded a rope longer than MaxStringLen")
	}
}

// TestRestoreSnapshotRefusesBadAtom checks that a restore refuses an atom whose
// string is outside the table, which the next save's mark would read.
func TestRestoreSnapshotRefusesBadAtom(t *testing.T) {
	// Point the last atom past the table for one save.
	v := New(RunHost{}, Limits{}, NewStrings())
	last := len(v.Atoms.AtomStrs) - 1
	v.Atoms.AtomStrs[last] = 1 << 20
	blob, err := v.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := New(RunHost{}, Limits{}, NewStrings()).RestoreSnapshot(blob, nil); err == nil {
		t.Error("restored an atom outside the string table")
	}
}
