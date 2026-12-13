package wgpu

// ViewDescriptor configures a texture view. Zero values inherit from the texture.
type ViewDescriptor struct {
	// Label is a debug name for the view.
	Label string
	// Format is the format of the view.
	Format TextureFormat
}
