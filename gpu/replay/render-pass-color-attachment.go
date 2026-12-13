package replay

// RenderPassColorAttachment describes one color attachment in a render pass.
type RenderPassColorAttachment struct {
	View          TextureView
	ResolveTarget TextureView
	Clear         bool
	ClearValue    ColorRGBA
	Store         bool
}
