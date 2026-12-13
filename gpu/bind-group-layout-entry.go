package gpu

// BindGroupLayoutEntry describes a parsed WebGPU bind group layout entry.
type BindGroupLayoutEntry struct {
	Binding          uint32
	Visibility       uint32
	Kind             string // "buffer", "sampler", or "texture"
	BufferType       BufferBindingType
	HasDynamicOffset bool
	MinBindingSize   uint64
	SamplerType      SamplerBindingType
	SampleType       TextureSampleType
	ViewDimension    TextureViewDimension
	Multisampled     bool
}
