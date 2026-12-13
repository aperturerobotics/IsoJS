package wgpu

// BufferLayout describes the texel layout of buffer data copied to or from a texture.
type BufferLayout struct {
	// Offset is the byte offset of the first texel in the buffer.
	Offset uint64
	// BytesPerRow is the stride in bytes between rows of texels.
	BytesPerRow uint32
	// RowsPerImage is the number of rows in each image of a 3D or layered copy.
	RowsPerImage uint32
}
