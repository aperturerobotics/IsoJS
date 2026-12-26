package gpu

import (
	"testing"

	basegpu "github.com/aperturerobotics/isojs/gpu"
)

type stubPresentDevice struct{}

func (stubPresentDevice) MaxTextureDimension2D() uint32                     { return 4096 }
func (stubPresentDevice) CreateSurface(*GpuSurface) (PresentSurface, error) { return nil, nil }
func (stubPresentDevice) CreateBlitPipeline(string) any                     { return nil }
func (stubPresentDevice) CreateEncoder() PresentEncoder                     { return nil }
func (stubPresentDevice) Submit(any)                                        {}
func (stubPresentDevice) IsLost() bool                                      { return false }

func BenchmarkBuildSurfaceConfig(b *testing.B) {
	caps := SurfaceCaps{
		Formats:    []string{"rgba8unorm-srgb", "bgra8unorm-srgb", "bgra8unorm", "rgba8unorm"},
		AlphaModes: []CompositeAlphaMode{AlphaModeOpaque, AlphaModePreMultiplied, AlphaModeInherit},
		CopyDst:    true,
	}
	dev := &Dev{
		Device: stubPresentDevice{},
		Format: "bgra8unorm",
	}
	b.ReportAllocs()
	for b.Loop() {
		cfg, err := buildSurfaceConfig(caps, dev, 1920, 1080, basegpu.AlphaPremultiplied)
		if err != nil || cfg.Format != "bgra8unorm" || cfg.AlphaMode != AlphaModePreMultiplied {
			b.Fatalf("unexpected cfg=%+v err=%v", cfg, err)
		}
	}
}
