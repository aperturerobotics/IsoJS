package gpu

// Canvas is the host-visible texture snapshot of a rendered GPU canvas.
type Canvas struct {
	Texture Texture
	Alpha   AlphaMode
	Version uint64
}
