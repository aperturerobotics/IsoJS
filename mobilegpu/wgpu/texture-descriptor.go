package wgpu

// TextureDescriptor configures a texture allocation.
type TextureDescriptor struct {
	Label  string
	Size   Extent3D
	Format TextureFormat
	Usage  uint32
}
