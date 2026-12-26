package gpu

import "testing"

type noopBlitEncoder struct{}

func (noopBlitEncoder) CopyTexture(PresentTexture, PresentTexture, uint32, uint32) {}
func (noopBlitEncoder) BlitTexture(PresentTexture, PresentTexture, string, any)    {}
func (noopBlitEncoder) Finish() any                                                { return nil }

type noopBlitDevice struct{}

func (noopBlitDevice) MaxTextureDimension2D() uint32                     { return 4096 }
func (noopBlitDevice) CreateSurface(*GpuSurface) (PresentSurface, error) { return nil, nil }
func (noopBlitDevice) CreateBlitPipeline(format string) any              { return format }
func (noopBlitDevice) CreateEncoder() PresentEncoder                     { return noopBlitEncoder{} }
func (noopBlitDevice) Submit(any)                                        {}
func (noopBlitDevice) IsLost() bool                                      { return false }

func BenchmarkBlitDrawHotFormat(b *testing.B) {
	dev := &Dev{Device: noopBlitDevice{}, Generation: 1}
	enc := noopBlitEncoder{}
	var blit Blit
	blit.Draw(dev, enc, nil, nil, "bgra8unorm")
	b.ReportAllocs()
	for b.Loop() {
		blit.Draw(dev, enc, nil, nil, "bgra8unorm")
	}
}
