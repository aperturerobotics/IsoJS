package program

// Limits configures execution time and resource bounds for a VM.
type Limits struct {
	// TimeoutMS is the wall clock budget in milliseconds, or nil for none.
	TimeoutMS *uint64
}
