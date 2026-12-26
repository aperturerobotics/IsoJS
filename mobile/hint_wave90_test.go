package mobile

import "testing"

func BenchmarkHintSessionTarget(b *testing.B) {
	h := NewHintSession(nil)
	b.ReportAllocs()
	for b.Loop() {
		if h.Target() != defaultTargetNanos {
			b.Fatal("unexpected target")
		}
	}
}
