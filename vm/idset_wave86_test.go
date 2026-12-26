package vm

import "testing"

func BenchmarkIdSetGrow512(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		var s IdSet
		for i := range 512 {
			s.Add(Id(i))
		}
	}
}
