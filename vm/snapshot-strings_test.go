package vm

import (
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
	snap := encodeSnapStrings(&st)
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
		if !st.bufs.At(int(id)).IsRope {
			t.Errorf("saving flattened rope %d", id)
		}
	}

	// Every string reads the same after a decode, ropes still unflattened.
	var got Strings
	if err := snap.decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Len() != st.Len() || !got.bufs.At(int(rope)).IsRope {
		t.Fatalf("decoded %d strings, rope %v", got.Len(), got.bufs.At(int(rope)).IsRope)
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
