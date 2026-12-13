package run

// EntryReadResult holds either an immediately read (key, value) pair or a Flow requesting a getter call.
type EntryReadResult struct {
	// Key is the entry's key, set when Pending is false.
	Key Value
	// Val is the entry's value, set when Pending is false.
	Val Value
	// Flow is the getter call to make, set when Pending is true.
	Flow *Flow
	// Pending is true when a getter call is needed before the pair is known.
	Pending bool
}
