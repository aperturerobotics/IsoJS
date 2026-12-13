package replay

// RenderPassColorAttachment describes one color attachment in a render pass.
type RenderPassColorAttachment struct {
	// View is the view drawn into.
	View TextureView
	// ResolveTarget is the view a multisampled result resolves into, or nil.
	ResolveTarget TextureView
	// Clear says the pass clears the view first instead of loading it.
	Clear bool
	// ClearValue is the color the pass clears the view to.
	ClearValue ColorRGBA
	// Store says the pass stores the result instead of discarding it.
	Store bool
}
