package replay

// TexelCopyBufferLayout describes linear buffer texel layout.
type TexelCopyBufferLayout struct {
	Offset       uint64
	BytesPerRow  *uint32
	RowsPerImage *uint32
}
