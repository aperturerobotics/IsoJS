package replay

// RenderPassDepthAttachment describes an optional depth attachment.
type RenderPassDepthAttachment struct {
	// View is the depth view drawn into.
	View TextureView
	// ReadOnly says the pass only reads depth.
	ReadOnly bool
	// Clear says the pass clears the depth first instead of loading it.
	Clear bool
	// ClearValue is the depth the pass clears to.
	ClearValue float32
	// Store says the pass stores the result instead of discarding it.
	Store bool
}
