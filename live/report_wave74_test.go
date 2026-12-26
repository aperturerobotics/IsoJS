package live

import (
	"testing"
	"time"
)

func BenchmarkSummarizeLatencies32(b *testing.B) {
	samples := make([]time.Duration, 32)
	for i := range samples {
		samples[i] = time.Duration(32-i) * time.Microsecond
	}
	b.ReportAllocs()
	b.ResetTimer()
	var sink LatencyStats
	for i := 0; i < b.N; i++ {
		var err error
		sink, err = SummarizeLatencies(samples)
		if err != nil {
			b.Fatal(err)
		}
	}
	_ = sink
}

func BenchmarkFormatReport(b *testing.B) {
	st := LatencyStats{
		Count: 100,
		Mean:  1250 * time.Microsecond,
		P50:   1100 * time.Microsecond,
		P99:   2400 * time.Microsecond,
		Max:   3100 * time.Microsecond,
	}
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = FormatReport("frame", st)
	}
	_ = sink
}
