package run

// EntryGetResult holds either an immediately read entry property value or a Flow requesting a getter call.
type EntryGetResult struct {
	// Val is the property value, set when Pending is false.
	Val Value
	// Flow is the getter call to make, set when Pending is true.
	Flow *Flow
	// Pending is true when a getter call is needed before the value is known.
	Pending bool
}
