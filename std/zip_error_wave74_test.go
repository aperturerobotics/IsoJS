package std

import "testing"

func BenchmarkZipErrorString(b *testing.B) {
	e1 := &ZipError{Kind: ZipErrMalformed, Detail: "bad header"}
	e2 := &ZipError{Kind: ZipErrChecksum, Detail: "index.js"}
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = e1.Error()
		sink = e2.Error()
	}
	_ = sink
}
