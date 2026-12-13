package gpu

// TextureDescriptor describes a canvas texture allocation.
type TextureDescriptor struct {
	Label  string
	Width  uint32
	Height uint32
	Format TextureFormat
}
