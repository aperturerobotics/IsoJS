package host

// Limits bounds a VM run. A zero field means no limit.
type Limits struct {
	TimeoutMS      uint64
	MaxOutputBytes uint64
	MaxHeapBytes   uint64
	// SliceMS bounds one uninterrupted stretch of execution.
	SliceMS        uint64
	Clock          Clock
	MaxValueDepth  uint64
	MaxSourceBytes uint64
	MaxSteps       uint64
}
