package wgpu

// FragmentState selects the fragment stage entry point and its color targets.
type FragmentState struct {
	Module     ShaderModule
	EntryPoint string
	Targets    []*ColorTargetState
}
