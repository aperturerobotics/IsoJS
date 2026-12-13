package reach

// Outcome represents a settled Result<Value, Value>.
type Outcome struct {
	Ok    bool
	Value Value
}
