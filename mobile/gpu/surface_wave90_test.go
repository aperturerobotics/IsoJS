package gpu

import "testing"

func BenchmarkGpuSurfaceLayerWindow(b *testing.B) {
	s, err := metalLayerForOS(0x12345678, "darwin", nil)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if ptr, ok := s.Layer(); !ok || ptr != 0x12345678 {
			b.Fatal("unexpected layer")
		}
		if _, ok := s.Window(); ok {
			b.Fatal("unexpected window")
		}
	}
}
