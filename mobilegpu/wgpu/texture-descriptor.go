package wgpu

// TextureDescriptor configures a texture allocation.
type TextureDescriptor struct {
	// Label is a debug name for the texture.
	Label string
	// Size is the size of the texture.
	Size Extent3D
	// Format is the format of the texture.
	Format TextureFormat
	// Usage is the set of usage flags of the texture.
	Usage uint32
}
