package wgpu

// BufferDescriptor configures a buffer allocation.
type BufferDescriptor struct {
	// Label is a debug name for the buffer.
	Label string
	// Size is the size of the buffer in bytes.
	Size uint64
	// Usage is the set of usage flags of the buffer.
	Usage uint32
}
