package mobilegpu

import (
	"testing"

	"github.com/aperturerobotics/isojs/gpu"
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

type stubSurfaceBackend struct {
	caps SurfaceCapabilities
}

func (s stubSurfaceBackend) Capabilities() SurfaceCapabilities { return s.caps }
func (s stubSurfaceBackend) Configure(SurfaceConfig)           {}
func (s stubSurfaceBackend) GetCurrentTexture() (SurfaceTextureStatus, *SurfaceTexture) {
	return 0, nil
}
func (s stubSurfaceBackend) Present(*SurfaceTexture) {}
func (s stubSurfaceBackend) Close()                  {}

func BenchmarkConfigureSurfaceNoFormat(b *testing.B) {
	surf := stubSurfaceBackend{caps: SurfaceCapabilities{}}
	dev := &Dev{MaxTextureDimension2D: 4096, Format: wgpu.FormatBGRA8Unorm}
	b.ReportAllocs()
	for b.Loop() {
		_, _ = configureSurface(surf, dev, 1920, 1080, gpu.AlphaPremultiplied)
	}
}
