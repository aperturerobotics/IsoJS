package mobilegpu

import "testing"

func BenchmarkGpuSurfaceLayerWindow(b *testing.B) {
	s := &GpuSurface{kind: nativeMetalLayer}
	s.ptr.Store(0x12345678)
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
