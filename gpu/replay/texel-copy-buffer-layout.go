package replay

// TexelCopyBufferLayout describes linear buffer texel layout.
type TexelCopyBufferLayout struct {
	// Offset is the byte offset of the first texel in the buffer.
	Offset uint64
	// BytesPerRow is the bytes between rows, or nil to leave it to the copy's
	// size.
	BytesPerRow *uint32
	// RowsPerImage is the rows between images, or nil to leave it to the copy's
	// size.
	RowsPerImage *uint32
}
