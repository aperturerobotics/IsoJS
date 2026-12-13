package gpu

// DepthStencilState describes parsed depth/stencil pipeline settings.
type DepthStencilState struct {
	Format              FormatName
	DepthWriteEnabled   *bool
	DepthCompare        CompareFunction
	HasDepthCompare     bool
	DepthBias           int32
	DepthBiasSlopeScale float32
	DepthBiasClamp      float32
}
