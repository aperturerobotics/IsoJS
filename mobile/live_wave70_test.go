package mobile

import "testing"

func BenchmarkDecodeSnapshotVersionError(b *testing.B) {
	raw := []byte("{\"format\":\"isojs-live\",\"version\":999}")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = decodeSnapshot(raw)
	}
}
