package gpu

// TextureViewDescriptor describes a parsed WebGPU texture view.
type TextureViewDescriptor struct {
	Format          FormatName
	HasFormat       bool
	Dimension       TextureViewDimension
	HasDimension    bool
	Aspect          TextureAspect
	BaseMipLevel    uint32
	MipLevelCount   *uint32
	BaseArrayLayer  uint32
	ArrayLayerCount *uint32
}
