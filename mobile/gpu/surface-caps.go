package gpu

// SurfaceCaps reports the formats, alpha modes, and usages a surface supports.
type SurfaceCaps struct {
	Formats    []string
	AlphaModes []CompositeAlphaMode
	CopyDst    bool
}
