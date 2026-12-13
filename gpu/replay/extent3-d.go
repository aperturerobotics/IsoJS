package replay

// Extent3D specifies 3D texture copy dimensions.
type Extent3D struct {
	// Width is the width in texels.
	Width uint32
	// Height is the height in texels.
	Height uint32
	// DepthOrArrayLayers is the depth of a 3D texture or the number of layers of
	// an array texture.
	DepthOrArrayLayers uint32
}
