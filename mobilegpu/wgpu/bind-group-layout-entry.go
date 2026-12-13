package wgpu

// BindGroupLayoutEntry describes one binding slot; Kind is "buffer", "texture", or "sampler".
type BindGroupLayoutEntry struct {
	Binding    uint32
	Visibility ShaderStage
	Kind       string
}
