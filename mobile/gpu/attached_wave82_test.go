package gpu

import (
	"testing"

	basegpu "github.com/aperturerobotics/isojs/gpu"
)

type stubLostSurface struct {
	status SurfaceStatus
}

func (s stubLostSurface) Capabilities() SurfaceCaps {
	return SurfaceCaps{
		Formats:    []string{"bgra8unorm"},
		AlphaModes: []CompositeAlphaMode{AlphaModeOpaque},
	}
}
func (s stubLostSurface) Configure(SurfaceConfig) error                      { return nil }
func (s stubLostSurface) GetCurrentTexture() (PresentTexture, SurfaceStatus) { return nil, s.status }
func (s stubLostSurface) Present(PresentTexture)                             {}

type stubAttachedDev struct {
	surf PresentSurface
}

func (d stubAttachedDev) MaxTextureDimension2D() uint32                     { return 4096 }
func (d stubAttachedDev) CreateSurface(*GpuSurface) (PresentSurface, error) { return d.surf, nil }
func (d stubAttachedDev) CreateBlitPipeline(string) any                     { return nil }
func (d stubAttachedDev) CreateEncoder() PresentEncoder                     { return nil }
func (d stubAttachedDev) Submit(any)                                        {}
func (d stubAttachedDev) IsLost() bool                                      { return false }

func BenchmarkAttachedSurfaceValidationError(b *testing.B) {
	surf := stubLostSurface{status: SurfaceValidation}
	dev := &Dev{Device: stubAttachedDev{surf: surf}, Format: "bgra8unorm", Generation: 1}
	frame := &Frame{Dev: dev, Alpha: basegpu.AlphaOpaque}
	att := NewAttached(nil, 100, 100)
	// Warm surface creation & configuration once.
	_, _ = att.Present(frame, nil)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := att.Present(frame, nil); err == nil {
			b.Fatal("expected validation error")
		}
	}
}
