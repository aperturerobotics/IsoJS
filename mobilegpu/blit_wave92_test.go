package mobilegpu

import (
	"testing"

	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

func BenchmarkBlitDrawHotFormat(b *testing.B) {
	dev := &Dev{Device: &mockDevice{}, Generation: 1}
	enc := dev.Device.CreateCommandEncoder()
	tex := &mockTex{size: wgpu.Extent3D{Width: 64, Height: 64}, format: wgpu.FormatBGRA8Unorm}
	var blit Blit
	blit.Draw(dev, enc, tex, tex, wgpu.FormatBGRA8Unorm)
	b.ReportAllocs()
	for b.Loop() {
		blit.Draw(dev, enc, tex, tex, wgpu.FormatBGRA8Unorm)
	}
}
