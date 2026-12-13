package replay

// BindGroupEntry describes one binding in a bind group.
type BindGroupEntry struct {
	// Binding is the binding index in the shader.
	Binding uint32
	// Buffer is the buffer range bound, for a buffer entry.
	Buffer *BufferBinding
	// Sampler is the sampler bound, for a sampler entry.
	Sampler Sampler
	// View is the texture view bound, for a view entry.
	View TextureView
}
