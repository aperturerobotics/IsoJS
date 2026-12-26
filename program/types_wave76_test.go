package program

import "testing"

func BenchmarkNewRunningSuspendError(b *testing.B) {
	one := []RunningCall{{Path: "api.fetch"}}
	three := []RunningCall{{Path: "api.fetch"}, {Path: "db.query"}, {Path: "fs.read"}}
	b.ReportAllocs()
	b.ResetTimer()
	var sink *SuspendError
	for i := 0; i < b.N; i++ {
		sink = newRunningSuspendError(one)
		sink = newRunningSuspendError(three)
	}
	_ = sink
}
