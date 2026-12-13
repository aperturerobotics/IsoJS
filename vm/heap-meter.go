package vm

// HeapMeter tracks approximate heap allocation debt against Limits.MaxHeapBytes.
type HeapMeter struct {
	// Debt is the approximate bytes charged so far.
	Debt uint64
	// Limit is the cap on Debt, where zero means no cap.
	Limit uint64
}
