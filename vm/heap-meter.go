package vm

// HeapMeter tracks approximate heap allocation debt against Limits.MaxHeapBytes.
type HeapMeter struct {
	// Debt is the approximate bytes charged so far.
	Debt uint64
	// Limit is the cap on Debt, where zero means no cap.
	Limit uint64
	// Measured is the live bytes the last mark measured, which reset Debt
	// to them, or zero before the first.
	Measured uint64
}

// measureDue reports whether a built-in loop's budget point should measure
// in place, psychoscript's HeapMeter::due (heap.rs 72): the debt passed the
// limit, and the run allocated at least a sixteenth of the limit since the
// last measure, so a run that keeps its heap near the limit marks at most
// once per that much allocation.
func (m *HeapMeter) measureDue() bool {
	return m.Limit > 0 && m.Debt > m.Limit && m.Debt-min(m.Measured, m.Debt) >= m.Limit/16
}
