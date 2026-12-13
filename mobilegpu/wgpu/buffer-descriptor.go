package wgpu

// BufferDescriptor configures a buffer allocation.
type BufferDescriptor struct {
	Label string
	Size  uint64
	Usage uint32
}
