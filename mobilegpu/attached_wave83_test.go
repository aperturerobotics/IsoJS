package mobilegpu

import (
	"testing"

	"github.com/aperturerobotics/isojs/gpu"
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

type stubValSurface struct {
	status SurfaceTextureStatus
}

func (s stubValSurface) Capabilities() SurfaceCapabilities {
	return SurfaceCapabilities{
		Formats:    []wgpu.TextureFormat{wgpu.FormatBGRA8Unorm},
		AlphaModes: []CompositeAlphaMode{CompositeAlphaOpaque},
	}
}
func (s stubValSurface) Configure(SurfaceConfig) {}
func (s stubValSurface) GetCurrentTexture() (SurfaceTextureStatus, *SurfaceTexture) {
	return s.status, nil
}
func (s stubValSurface) Present(*SurfaceTexture) {}
func (s stubValSurface) Close()                  {}

func BenchmarkAttachedTryPresentValidationErr(b *testing.B) {
	surf := stubValSurface{status: SurfaceTextureValidation}
	dev := &Dev{MaxTextureDimension2D: 4096, Format: wgpu.FormatBGRA8Unorm, Generation: 1}
	frame := &Frame{Dev: dev, Alpha: gpu.AlphaOpaque}
	att := NewAttached(nil, 100, 100)
	att.surface = &madeSurface{
		surface:   surf,
		hasConfig: true,
		gen:       1,
		askedW:    100,
		askedH:    100,
		alpha:     gpu.AlphaOpaque,
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := att.tryPresent(frame, nil); err == nil {
			b.Fatal("expected validation error")
		}
	}
}
