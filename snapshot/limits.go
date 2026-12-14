package snapshot

// Limits configures execution bounds for a VM run.
//
// The source size cap is not a VM limit: source is bounded where it is
// compiled, through compiler.CheckSourceSize, and a VM only runs compiled
// code, as psychoscript leaves max_source_bytes out of a restored state.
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
	// MaxSteps bounds the number of executed instructions.
	MaxSteps *uint64
}
