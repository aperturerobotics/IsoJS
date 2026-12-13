package gpu

// BindGroupLayoutEntry describes a parsed WebGPU bind group layout entry.
type BindGroupLayoutEntry struct {
	// Binding is the binding index in the shader.
	Binding uint32
	// Visibility is the bit set of shader stages that see the binding.
	Visibility uint32
	// Kind is the binding's resource kind.
	Kind string // "buffer", "sampler", or "texture"
	// BufferType is the buffer's binding type, for a buffer binding.
	BufferType BufferBindingType
	// HasDynamicOffset says the buffer binding takes a dynamic offset.
	HasDynamicOffset bool
	// MinBindingSize is the smallest buffer size the binding accepts, in bytes.
	MinBindingSize uint64
	// SamplerType is the sampler's binding type, for a sampler binding.
	SamplerType SamplerBindingType
	// SampleType is the texture's sample type, for a texture binding.
	SampleType TextureSampleType
	// ViewDimension is the texture view's dimension, for a texture binding.
	ViewDimension TextureViewDimension
	// Multisampled says the texture binding is multisampled.
	Multisampled bool
}
