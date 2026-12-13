package replay

// BufferBinding describes a buffer entry in a bind group.
type BufferBinding struct {
	Buffer Buffer
	Offset uint64
	Size   *uint64
}
