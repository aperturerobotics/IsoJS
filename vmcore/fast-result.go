package vmcore

// FastResult is the fast path's outcome: under FastJSON, the value's JSON,
// nil for undefined.
type FastResult struct {
	// Kind tells whether the fast path made JSON or the walk is needed.
	Kind FastKind
	// Data is the JSON, set under FastJSON; nil stands for undefined.
	Data *Data
}
