package replay

// RenderPassDesc describes a render pass's attachments.
type RenderPassDesc struct {
	// ColorAttachments is the pass's color attachments; a nil entry is an empty
	// slot.
	ColorAttachments []*RenderPassColorAttachment
	// DepthAttachment is the pass's depth attachment, or nil.
	DepthAttachment *RenderPassDepthAttachment
}
