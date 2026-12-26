package gpu

import "testing"

func BenchmarkRecordSubmitTimeIdle(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		recordSubmitTime(1.25)
	}
}
