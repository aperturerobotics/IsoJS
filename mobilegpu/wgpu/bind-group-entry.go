package wgpu

// BindGroupEntry binds one resource to a slot. Exactly one of View, Sampler,
// or Buffer is set.
type BindGroupEntry struct {
	Binding uint32
	View    TextureView
	Sampler Sampler
	Buffer  Buffer
	Offset  uint64
	Size    uint64
}
