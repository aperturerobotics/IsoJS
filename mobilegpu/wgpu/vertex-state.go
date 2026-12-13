package wgpu

// VertexState selects the vertex stage entry point.
type VertexState struct {
	// Module is the shader module that holds the vertex stage.
	Module ShaderModule
	// EntryPoint is the name of the vertex stage function in Module.
	EntryPoint string
}
