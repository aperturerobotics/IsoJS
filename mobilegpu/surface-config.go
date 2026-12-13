package mobilegpu

import (
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// SurfaceConfig describes a configured swapchain.
type SurfaceConfig struct {
	// Usage is the texture usage.
	Usage SurfaceUsageFlags
	// Format is the texture format.
	Format wgpu.TextureFormat
	// Width is the width in pixels.
	Width uint32
	// Height is the height in pixels.
	Height uint32
	// AlphaMode is how the swapchain composites alpha.
	AlphaMode CompositeAlphaMode
	// DesiredMaximumFrameLatency is the number of frames the swapchain may queue.
	DesiredMaximumFrameLatency uint32
}
