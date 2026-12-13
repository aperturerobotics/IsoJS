package snapshot

// Limits configures execution bounds for a VM run.
type Limits struct {
	// TimeoutMS bounds the execution time in milliseconds.
	TimeoutMS *uint64
	// MaxOutputBytes bounds the console output.
	MaxOutputBytes *uint64
	// MaxHeapBytes bounds the memory of the VM.
	MaxHeapBytes *uint64
	// SliceMS bounds the length of one uninterrupted execution slice.
	SliceMS *uint64
	// Clock selects the time source used by the limits.
	Clock Clock
	// MaxValueDepth bounds the nesting depth of values crossing the host boundary.
	MaxValueDepth *uint64
	// MaxSourceBytes bounds the size of the program source.
	MaxSourceBytes *uint64
	// MaxSteps bounds the number of executed instructions.
	MaxSteps *uint64
}
