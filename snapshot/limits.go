package snapshot

// Limits configures execution bounds for a VM run.
type Limits struct {
	TimeoutMS      *uint64
	MaxOutputBytes *uint64
	MaxHeapBytes   *uint64
	SliceMS        *uint64
	Clock          Clock
	MaxValueDepth  *uint64
	MaxSourceBytes *uint64
	MaxSteps       *uint64
}
