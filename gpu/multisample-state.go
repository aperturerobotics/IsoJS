package gpu

// MultisampleState describes pipeline multisampling settings.
type MultisampleState struct {
	Count                  uint32
	Mask                   uint64
	AlphaToCoverageEnabled bool
}
