package gpu

// SurfaceCaps reports the formats, alpha modes, and usages a surface supports.
type SurfaceCaps struct {
	// Formats is the texture formats the surface can be configured with.
	Formats []string
	// AlphaModes is the alpha modes the surface can composite with.
	AlphaModes []CompositeAlphaMode
	// CopyDst says the surface's textures can be copied into.
	CopyDst bool
}
