package wgpu

// RenderPassDescriptor configures a render pass.
type RenderPassDescriptor struct {
	Label            string
	ColorAttachments []*ColorAttachment
}
