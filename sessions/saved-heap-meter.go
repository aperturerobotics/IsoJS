package sessions

// SavedHeapMeter preserves previous heap meter state across EnterWith.
type SavedHeapMeter struct {
	Prev *HeapMeter
}
