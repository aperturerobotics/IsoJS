package gpu

import "testing"

type fakeLowDevice struct{ Device }

func (fakeLowDevice) Limits() Limits { return Limits{} }

func BenchmarkGPUCheckDeviceErrors(b *testing.B) {
	dev := fakeLowDevice{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = checkDevice(dev, TextureFormat(99))
		_ = checkDevice(dev, FormatRgba8Unorm)
	}
}
