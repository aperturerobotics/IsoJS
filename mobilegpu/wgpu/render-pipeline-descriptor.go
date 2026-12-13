package wgpu

// RenderPipelineDescriptor configures a render pipeline.
type RenderPipelineDescriptor struct {
	// Label is a debug name for the pipeline.
	Label string
	// Layout is the layout of the bind groups the pipeline uses.
	Layout PipelineLayout
	// Vertex describes the vertex stage.
	Vertex VertexState
	// Fragment describes the fragment stage, and is nil for a pipeline without
	// one.
	Fragment *FragmentState
}
