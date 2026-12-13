package gpu

import (
	basegpu "github.com/aperturerobotics/isojs/gpu"
)

// CanvasTexture describes the latest rendered texture for a canvas key.
type CanvasTexture struct {
	// Version counts the canvas's draws; it changes when the program draws to the
	// canvas again.
	Version uint64
	// Alpha says whether the canvas's texture is opaque or has transparency.
	Alpha basegpu.AlphaMode
	// Texture is the rendered texture.
	Texture PresentTexture
}
