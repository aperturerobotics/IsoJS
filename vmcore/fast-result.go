package vmcore

// FastResult is the fast path's outcome: under FastJSON, the value's JSON,
// nil for undefined.
type FastResult struct {
	Kind FastKind
	Data *Data
}
