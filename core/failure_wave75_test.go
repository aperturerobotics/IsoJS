package core

import "testing"

func BenchmarkFailureError(b *testing.B) {
	f := Failure{Kind: "TypeError", Message: "invalid argument"}
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = f.Error()
	}
	_ = sink
}
