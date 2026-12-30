package mobilegpu

import (
	"github.com/s4wave/isojs/mobilegpu/wgpu"
)

// SurfaceTexture is one acquired swapchain drawable.
type SurfaceTexture struct {
	// Texture is the texture to draw into.
	Texture wgpu.Texture
}
