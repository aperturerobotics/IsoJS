package gpu

import (
	basegpu "github.com/aperturerobotics/isojs/gpu"
)

// Frame is a canvas's newest rendered texture and the device generation that owns it.
type Frame struct {
	Texture PresentTexture
	Alpha   basegpu.AlphaMode
	Dev     *Dev
}
