package wgpu

// ColorAttachment is one color attachment of a render pass.
type ColorAttachment struct {
	View TextureView
	Ops  ColorOperations
}
