package sessions

// ReadResult is the outcome of reading a property or element from an object.
type ReadResult struct {
	// IsGetter is set when the read found a getter that the caller must call.
	IsGetter bool
	// Val is the value read, or the getter when IsGetter is set.
	Val Value
}
