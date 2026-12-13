package gpu

// BlendComponent describes one channel (color or alpha) of a blend state.
type BlendComponent struct {
	// SrcFactor is the factor the source color is multiplied by.
	SrcFactor BlendFactor
	// DstFactor is the factor the destination color is multiplied by.
	DstFactor BlendFactor
	// Operation is how the scaled source and destination combine.
	Operation BlendOperation
}
