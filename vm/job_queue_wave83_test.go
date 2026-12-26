package vm

import "testing"

func BenchmarkJobQueueGrow128(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		var q JobQueue
		for range 128 {
			q.Push(Job{})
		}
		for range 32 {
			_ = q.Take()
			q.Release()
		}
		for range 33 {
			q.Push(Job{})
		}
	}
}
