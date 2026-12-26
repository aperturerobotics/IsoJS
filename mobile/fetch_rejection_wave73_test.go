package mobile

import "testing"

func BenchmarkFetchRejectionErrorAndDenial(b *testing.B) {
	r := NewFetchRejection("CapabilityDenied", "host not allowed")
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = r.Error()
		sink, _ = r.Denial()
	}
	_ = sink
}
