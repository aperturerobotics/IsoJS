package program

import "testing"

func BenchmarkSharedUnwatchedEnterLeaveAndTake(b *testing.B) {
	s := NewShared()
	b.ReportAllocs()
	for b.Loop() {
		s.EnterSync("fetch", "http.get")
		s.LeaveSync()
		if ok, _ := s.takeRequest(); ok {
			b.Fatal("unexpected request")
		}
	}
}
