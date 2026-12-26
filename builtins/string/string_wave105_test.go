package strbuiltin

import "testing"

func BenchmarkIndexUnits256(b *testing.B) {
	h := make([]uint16, 256)
	for i := range h {
		h[i] = uint16('a' + (i % 25))
	}
	n := []uint16{'z', 'z', 'z'}
	h[240], h[241], h[242] = 'z', 'z', 'z'
	b.ReportAllocs()
	for b.Loop() {
		if idx := indexUnits(h, n, 0); idx != 240 {
			b.Fatal(idx)
		}
	}
}

func BenchmarkSplitUnits256(b *testing.B) {
	h := make([]uint16, 256)
	for i := range h {
		h[i] = uint16('a' + (i % 25))
	}
	for _, pos := range []int{40, 100, 160, 220} {
		h[pos], h[pos+1] = ':', ':'
	}
	sep := []uint16{':', ':'}
	b.ReportAllocs()
	for b.Loop() {
		parts := splitUnits(h, sep, 100)
		if len(parts) != 5 {
			b.Fatal(len(parts))
		}
	}
}

func TestIndexAndSplitUnitsWave105(t *testing.T) {
	h := []uint16{'a', 'b', 'c', 'd', 'b', 'c'}
	if got := indexUnits(h, []uint16{'b', 'c'}, 0); got != 1 {
		t.Fatalf("indexUnits(0) = %d", got)
	}
	if got := indexUnits(h, []uint16{'b', 'c'}, 2); got != 4 {
		t.Fatalf("indexUnits(2) = %d", got)
	}
	if got := indexUnits(h, []uint16{'z'}, 0); got != -1 {
		t.Fatalf("indexUnits(miss) = %d", got)
	}
	if got := indexUnits(h, nil, 3); got != 3 {
		t.Fatalf("indexUnits(empty) = %d", got)
	}
	parts := splitUnits(h, []uint16{'b', 'c'}, 10)
	if len(parts) != 3 || parts[0] != "a" || parts[1] != "d" || parts[2] != "" {
		t.Fatalf("splitUnits = %q", parts)
	}
}
