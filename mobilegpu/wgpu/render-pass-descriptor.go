package wgpu

// RenderPassDescriptor configures a render pass.
type RenderPassDescriptor struct {
	// Label is a debug name for the pass.
	Label string
	// ColorAttachments lists the color attachments the pass draws to.
	ColorAttachments []*ColorAttachment
}
