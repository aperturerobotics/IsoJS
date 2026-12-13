package wgpu

// BindGroupLayoutEntry describes one binding slot; Kind is "buffer", "texture", or "sampler".
type BindGroupLayoutEntry struct {
	// Binding is the binding slot the entry describes.
	Binding uint32
	// Visibility is the set of shader stages that can see the binding.
	Visibility ShaderStage
	// Kind is the resource type of the binding.
	Kind string
}
