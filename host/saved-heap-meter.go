package host

// SavedHeapMeter is the heap meter state a scoped limit override replaced,
// for RestoreHeapLimit.
type SavedHeapMeter struct {
	// Kind says what EnterHeapLimit changed.
	Kind SavedHeapMeterKind
	// Meter is the paused meter, for SavedHeapMeterPaused.
	Meter *HeapMeter
	// Limit is the previous limit, for SavedHeapMeterLimit.
	Limit *uint64
}
