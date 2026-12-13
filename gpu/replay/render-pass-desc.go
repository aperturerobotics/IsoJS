package replay

// RenderPassDesc describes a render pass's attachments.
type RenderPassDesc struct {
	ColorAttachments []*RenderPassColorAttachment
	DepthAttachment  *RenderPassDepthAttachment
}
