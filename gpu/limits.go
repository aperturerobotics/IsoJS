package gpu

// Limits describes device capabilities validated against DeviceLimits.
type Limits struct {
	MaxTextureDimension2D   uint32
	MaxBufferSize           uint64
	MaxBindGroups           uint32
	MaxBindingsPerBindGroup uint32
	MaxNonSamplerBindings   uint32
}
