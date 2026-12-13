package gpu

// Limits describes device capabilities validated against DeviceLimits.
type Limits struct {
	// MaxTextureDimension2D is the largest width or height of a 2D texture.
	MaxTextureDimension2D uint32
	// MaxBufferSize is the largest buffer size in bytes.
	MaxBufferSize uint64
	// MaxBindGroups is the most bind groups a pipeline layout has.
	MaxBindGroups uint32
	// MaxBindingsPerBindGroup is the most bindings in one bind group.
	MaxBindingsPerBindGroup uint32
	// MaxNonSamplerBindings is the most bindings other than samplers the device
	// allows.
	MaxNonSamplerBindings uint32
}
