package wgpu

// ViewDescriptor configures a texture view. Zero values inherit from the texture.
type ViewDescriptor struct {
	Label  string
	Format TextureFormat
}
