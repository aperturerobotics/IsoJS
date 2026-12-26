package mobile

import "testing"

func BenchmarkIsoJSErrorString(b *testing.B) {
	e := &IsoJSError{Kind: ErrorRuntime, RuntimeKind: "TypeError", ReasonText: "undefined is not a function"}
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = e.Error()
	}
	_ = sink
}
