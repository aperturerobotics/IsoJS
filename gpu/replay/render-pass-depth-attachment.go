package replay

// RenderPassDepthAttachment describes an optional depth attachment.
type RenderPassDepthAttachment struct {
	View       TextureView
	ReadOnly   bool
	Clear      bool
	ClearValue float32
	Store      bool
}
