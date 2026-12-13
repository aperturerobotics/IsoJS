package gpu

import (
	basegpu "github.com/aperturerobotics/isojs/gpu"
)

// Frame is a canvas's newest rendered texture and the device generation that owns it.
type Frame struct {
	// Texture is the rendered texture to show.
	Texture PresentTexture
	// Alpha is the texture's alpha mode.
	Alpha basegpu.AlphaMode
	// Dev is the device that owns the texture.
	Dev *Dev
}
