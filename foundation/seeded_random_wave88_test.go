package foundation

import "testing"

func BenchmarkSeededRandomNextFloat64(b *testing.B) {
	r := NewSeededRandom(0x123456789abcdef0)
	b.ReportAllocs()
	for b.Loop() {
		_, _ = r.NextFloat64()
	}
}

func BenchmarkSeededRandomFillBytes64(b *testing.B) {
	r := NewSeededRandom(0x123456789abcdef0)
	var buf [64]byte
	b.ReportAllocs()
	for b.Loop() {
		_ = r.FillBytes(buf[:])
	}
}
