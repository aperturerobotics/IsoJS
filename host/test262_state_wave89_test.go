package host

import "testing"

func BenchmarkTest262StateDoneResult(b *testing.B) {
	msg := "err"
	b.ReportAllocs()
	for b.Loop() {
		var s Test262State
		s.Done(&msg)
		_, _ = s.Result()
	}
}
