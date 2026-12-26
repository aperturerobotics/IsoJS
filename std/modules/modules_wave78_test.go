package modules

import "testing"

func BenchmarkModulesUnknownError(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = unknownModule("./missing.js")
	}
}
