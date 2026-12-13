package mobilegpu

import (
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// SurfaceConfig describes a configured swapchain.
type SurfaceConfig struct {
	Usage                      SurfaceUsageFlags
	Format                     wgpu.TextureFormat
	Width                      uint32
	Height                     uint32
	AlphaMode                  CompositeAlphaMode
	DesiredMaximumFrameLatency uint32
}
