package vm

import (
	"strings"
	"testing"
)

func buildRopeSnapshot(leafCount, ropeChain int) snapStrings {
	var st Strings
	var ids []StrID
	for i := range leafCount {
		ids = append(ids, st.pushLeaf(strings.Repeat("a", 8+i%16), true, 0))
	}
	if ropeChain > 0 && len(ids) >= 2 {
		cur := ids[0]
		for i := range ropeChain {
			next := ids[(i+1)%len(ids)]
			cur = st.pushRope(cur, next, entryLen(st.bufs.At(int(cur)))+entryLen(st.bufs.At(int(next))), true, 0)
		}
	}
	return encodeSnapStrings(&st, func(StrID) bool { return true })
}

func TestSnapStringsWave79CycleAndBounds(t *testing.T) {
	// Cycle detection must remain intact.
	s := snapStrings{
		Chunk: []uint{0, 0},
		Off:   []uint{0, 0},
		Len:   []uint{0, 0},
		Ropes: []snapRope{
			{ID: 0, Left: 1, Right: 1},
			{ID: 1, Left: 0, Right: 0},
		},
	}
	var st Strings
	err := s.decode(&st)
	if err == nil || !strings.Contains(err.Error(), "contains itself") {
		t.Fatalf("expected cycle error, got: %v", err)
	}
}

func BenchmarkSnapStringsDecodeNoRopes(b *testing.B) {
	snap := buildRopeSnapshot(64, 0)
	b.ReportAllocs()
	for b.Loop() {
		var st Strings
		if err := snap.decode(&st); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSnapStringsMeasureRopes(b *testing.B) {
	snap := buildRopeSnapshot(32, 128)
	b.ReportAllocs()
	for b.Loop() {
		var st Strings
		if err := snap.decode(&st); err != nil {
			b.Fatal(err)
		}
	}
}
