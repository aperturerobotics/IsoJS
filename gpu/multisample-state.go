package gpu

// MultisampleState describes pipeline multisampling settings.
type MultisampleState struct {
	// Count is the number of samples per pixel.
	Count uint32
	// Mask is the bit mask of samples that are written.
	Mask uint64
	// AlphaToCoverageEnabled says the pipeline turns alpha into sample coverage.
	AlphaToCoverageEnabled bool
}
