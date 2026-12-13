package sessions

// SavedHeapMeter preserves previous heap meter state across EnterWith.
type SavedHeapMeter struct {
	// Prev is the heap meter that was in force before the call.
	Prev *HeapMeter
}
