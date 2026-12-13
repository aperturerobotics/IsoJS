package wgpu

// BindGroupEntry binds one resource to a slot. Exactly one of View, Sampler,
// or Buffer is set.
type BindGroupEntry struct {
	// Binding is the binding slot the resource is bound to.
	Binding uint32
	// View is the texture view to bind, when the entry binds a view.
	View TextureView
	// Sampler is the sampler to bind, when the entry binds a sampler.
	Sampler Sampler
	// Buffer is the buffer to bind, when the entry binds a buffer.
	Buffer Buffer
	// Offset is the byte offset of the bound range within Buffer.
	Offset uint64
	// Size is the byte size of the bound range within Buffer.
	Size uint64
}
