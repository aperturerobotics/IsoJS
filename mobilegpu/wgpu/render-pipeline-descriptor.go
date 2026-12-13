package wgpu

// RenderPipelineDescriptor configures a render pipeline.
type RenderPipelineDescriptor struct {
	Label    string
	Layout   PipelineLayout
	Vertex   VertexState
	Fragment *FragmentState
}
