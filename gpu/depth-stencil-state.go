package gpu

// DepthStencilState describes parsed depth/stencil pipeline settings.
type DepthStencilState struct {
	// Format is the depth and stencil texture's format.
	Format FormatName
	// DepthWriteEnabled says whether depth writes are enabled, or nil when unset.
	DepthWriteEnabled *bool
	// DepthCompare is the depth comparison, when HasDepthCompare is set.
	DepthCompare CompareFunction
	// HasDepthCompare says the pipeline set DepthCompare.
	HasDepthCompare bool
	// DepthBias is the constant depth bias added to each fragment.
	DepthBias int32
	// DepthBiasSlopeScale is the depth bias scaled by a fragment's slope.
	DepthBiasSlopeScale float32
	// DepthBiasClamp is the largest depth bias a fragment gets.
	DepthBiasClamp float32
}
