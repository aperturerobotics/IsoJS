package providers

import "testing"

func BenchmarkFixedClockNowAndAdvance(b *testing.B) {
	c := NewFixedClock(1700000000000)
	b.ReportAllocs()
	for b.Loop() {
		_, _ = c.NowMillis()
		_ = c.Advance(1)
	}
}
