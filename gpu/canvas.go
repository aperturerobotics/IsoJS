package gpu

// Canvas is the host-visible texture snapshot of a rendered GPU canvas.
type Canvas struct {
	// Texture is the canvas's rendered texture.
	Texture Texture
	// Alpha is how the texture's alpha is composited.
	Alpha AlphaMode
	// Version counts the render passes that drew to the canvas.
	Version uint64
}
