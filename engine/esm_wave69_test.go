package engine

import "testing"

func BenchmarkEngineESMUnconfiguredError(b *testing.B) {
	s := &Session{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = s.loadESModule("", "./missing.js")
	}
}
