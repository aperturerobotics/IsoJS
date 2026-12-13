package wgpu

// FragmentState selects the fragment stage entry point and its color targets.
type FragmentState struct {
	// Module is the shader module that holds the fragment stage.
	Module ShaderModule
	// EntryPoint is the name of the fragment stage function in Module.
	EntryPoint string
	// Targets describes the color outputs of the stage.
	Targets []*ColorTargetState
}
