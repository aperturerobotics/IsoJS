package reach

// Outcome represents a settled Result<Value, Value>.
type Outcome struct {
	// Ok is set when the outcome is a value and clear when it is an error.
	Ok bool
	// Value is the value or error.
	Value Value
}
