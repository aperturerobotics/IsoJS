package runtime

// HeapStats records heap measurement telemetry for a run.
type HeapStats struct {
	ReachableBytes uint64
	Measurements   uint64
}
