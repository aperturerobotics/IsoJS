package run

import "testing"

func BenchmarkCompiledString(b *testing.B) {
	c := &Compiled{code: "const x = 1 + 2;"}
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = c.String()
	}
	_ = sink
}
