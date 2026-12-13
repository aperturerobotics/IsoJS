package replay

// BufferBinding describes a buffer entry in a bind group.
type BufferBinding struct {
	// Buffer is the bound buffer.
	Buffer Buffer
	// Offset is the byte offset of the bound range; it is a multiple of Alignment.
	Offset uint64
	// Size is the byte size of the bound range, or nil for the rest of the buffer.
	Size *uint64
}
