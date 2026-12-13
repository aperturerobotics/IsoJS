package replay

// BindGroupEntry describes one binding in a bind group.
type BindGroupEntry struct {
	Binding uint32
	Buffer  *BufferBinding
	Sampler Sampler
	View    TextureView
}
