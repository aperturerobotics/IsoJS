package mobilegpu

import (
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// SurfaceTexture is one acquired swapchain drawable.
type SurfaceTexture struct {
	Texture wgpu.Texture
}
