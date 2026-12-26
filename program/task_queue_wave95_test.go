package program

import "testing"

func BenchmarkTaskQueueEmptyPoll(b *testing.B) {
	var q TaskQueue
	b.ReportAllocs()
	for b.Loop() {
		if q.HasReady() {
			b.Fatal("expected empty")
		}
		if res := q.PollReady(); res != nil {
			b.Fatal("expected nil")
		}
	}
}
