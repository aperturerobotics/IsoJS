package gpu

import (
	basegpu "github.com/aperturerobotics/isojs/gpu"
)

// CanvasTexture describes the latest rendered texture for a canvas key.
type CanvasTexture struct {
	Version uint64
	Alpha   basegpu.AlphaMode
	Texture PresentTexture
}
