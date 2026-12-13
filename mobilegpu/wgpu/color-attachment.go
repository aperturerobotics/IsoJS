package wgpu

// ColorAttachment is one color attachment of a render pass.
type ColorAttachment struct {
	// View is the texture view the pass draws to.
	View TextureView
	// Ops selects how the pass loads and stores the view.
	Ops ColorOperations
}
