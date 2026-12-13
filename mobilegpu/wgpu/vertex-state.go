package wgpu

// VertexState selects the vertex stage entry point.
type VertexState struct {
	Module     ShaderModule
	EntryPoint string
}
