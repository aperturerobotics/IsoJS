package mobilegpu

import (
	"github.com/aperturerobotics/isojs/gpu"
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// Frame is a canvas's newest rendered texture and its device generation.
type Frame struct {
	// Texture is the rendered texture.
	Texture wgpu.Texture
	// Alpha is how the texture's alpha composites.
	Alpha gpu.AlphaMode
	// Dev is the device generation the texture belongs to.
	Dev *Dev
}
