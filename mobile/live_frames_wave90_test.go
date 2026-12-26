package mobile

import "testing"

func BenchmarkLiveFramesSendClosed(b *testing.B) {
	lf := AdoptLiveFrames(nil)
	var f Frame
	b.ReportAllocs()
	for b.Loop() {
		if lf.Send(f) != 1 {
			b.Fatal("expected 1")
		}
	}
}
