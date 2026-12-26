package hostfunc

import "testing"

func BenchmarkSharedBytesLendTake(b *testing.B) {
	sb := NewSharedBytes(nil)
	data := []byte("hello world")
	b.ReportAllocs()
	for b.Loop() {
		sb.Lend(data)
		_ = sb.Take()
	}
}
