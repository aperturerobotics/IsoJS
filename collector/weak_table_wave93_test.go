package collector

import "testing"

func BenchmarkWeakTableClone128(b *testing.B) {
	w := NewWeakTable()
	for i := range 128 {
		w.Set(Id(i+1), UndefValue())
	}
	b.ReportAllocs()
	for b.Loop() {
		cp := w.Clone()
		if cp.Live != 128 {
			b.Fatal("bad clone")
		}
	}
}
