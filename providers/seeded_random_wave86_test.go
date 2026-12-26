package providers

import "testing"

func BenchmarkSeededRandomNextFloat64(b *testing.B) {
	r := NewSeededRandom(0x123456789abcdef0)
	b.ReportAllocs()
	for b.Loop() {
		_, _ = r.NextFloat64()
	}
}
