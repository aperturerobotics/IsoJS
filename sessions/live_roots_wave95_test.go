package sessions

import "testing"

func BenchmarkLiveRootsValuesEmpty(b *testing.B) {
	lr := &LiveRoots{liveID: 1}
	roots := make([]Root, 64)
	for i := range roots {
		r, ok := lr.Insert(ValueUndef())
		if !ok {
			b.Fatal("insert failed")
		}
		roots[i] = r
	}
	for _, r := range roots {
		lr.Remove(r)
	}
	b.ReportAllocs()
	for b.Loop() {
		if vals := lr.Values(); len(vals) != 0 {
			b.Fatalf("expected 0, got %d", len(vals))
		}
	}
}
