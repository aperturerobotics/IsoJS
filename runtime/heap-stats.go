package runtime

// HeapStats records heap measurement telemetry for a run.
type HeapStats struct {
	// ReachableBytes is the most recently measured reachable heap size in bytes.
	ReachableBytes uint64
	// Measurements is how many measurements have been taken.
	Measurements uint64
}
