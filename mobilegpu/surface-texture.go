package mobilegpu

import (
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// SurfaceTexture is one acquired swapchain drawable.
type SurfaceTexture struct {
	// Texture is the texture to draw into.
	Texture wgpu.Texture
}
