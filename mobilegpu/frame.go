package mobilegpu

import (
	"github.com/aperturerobotics/isojs/gpu"
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// Frame is a canvas's newest rendered texture and its device generation.
type Frame struct {
	Texture wgpu.Texture
	Alpha   gpu.AlphaMode
	Dev     *Dev
}
