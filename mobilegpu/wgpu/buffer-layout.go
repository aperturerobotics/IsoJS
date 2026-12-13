package wgpu

// BufferLayout describes the texel layout of buffer data copied to or from a texture.
type BufferLayout struct {
	Offset       uint64
	BytesPerRow  uint32
	RowsPerImage uint32
}
