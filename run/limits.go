package run

// Limits bounds what a run may use.
type Limits struct {
	// MaxSourceBytes is the largest source a run accepts, with nil meaning
	// DefaultMaxSourceBytes.
	MaxSourceBytes *int
	// MaxOutputBytes is the most bytes of result and logs kept, with nil meaning
	// no bound.
	MaxOutputBytes *int
	// MaxSteps is a step bound the host can set, which this package does not read.
	MaxSteps *uint64
	// TimeoutMs is a time bound the host can set, which this package does not
	// read.
	TimeoutMs *uint64
	// MaxHeapBytes is a heap bound the host can set, which this package does not
	// read.
	MaxHeapBytes *uint64
}

// SourceLimit returns the largest source a run accepts.
func (l Limits) SourceLimit() int {
	if l.MaxSourceBytes != nil {
		return *l.MaxSourceBytes
	}
	return DefaultMaxSourceBytes
}
