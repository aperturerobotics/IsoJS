package gpu

// TextureViewDescriptor describes a parsed WebGPU texture view.
type TextureViewDescriptor struct {
	// Format is the view's format, when HasFormat is set.
	Format FormatName
	// HasFormat says the descriptor set Format.
	HasFormat bool
	// Dimension is the view's dimension, when HasDimension is set.
	Dimension TextureViewDimension
	// HasDimension says the descriptor set Dimension.
	HasDimension bool
	// Aspect is which aspect of the texture the view covers.
	Aspect TextureAspect
	// BaseMipLevel is the first mip level of the view.
	BaseMipLevel uint32
	// MipLevelCount is how many mip levels the view covers, or nil for the rest.
	MipLevelCount *uint32
	// BaseArrayLayer is the first array layer of the view.
	BaseArrayLayer uint32
	// ArrayLayerCount is how many array layers the view covers, or nil for the
	// rest.
	ArrayLayerCount *uint32
}
