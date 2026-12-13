package run

// Limits bounds what a run may use.
type Limits struct {
	MaxSourceBytes *int
	MaxOutputBytes *int
	MaxSteps       *uint64
	TimeoutMs      *uint64
	MaxHeapBytes   *uint64
}

// SourceLimit returns the largest source a run accepts.
func (l Limits) SourceLimit() int {
	if l.MaxSourceBytes != nil {
		return *l.MaxSourceBytes
	}
	return DefaultMaxSourceBytes
}
