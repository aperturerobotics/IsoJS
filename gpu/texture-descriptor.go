package gpu

// TextureDescriptor describes a canvas texture allocation.
type TextureDescriptor struct {
	// Label names the texture for diagnostics.
	Label string
	// Width is the width in pixels.
	Width uint32
	// Height is the height in pixels.
	Height uint32
	// Format is the pixel format.
	Format TextureFormat
}
