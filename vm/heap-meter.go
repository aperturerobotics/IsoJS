package vm

// HeapMeter tracks approximate heap allocation debt against Limits.MaxHeapBytes.
type HeapMeter struct {
	Debt  uint64
	Limit uint64
}
