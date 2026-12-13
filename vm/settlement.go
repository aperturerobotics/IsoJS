package vm

// Settlement represents the outcome of an asynchronous host task.
type Settlement struct {
	Value       Value
	Err         Value
	IsErr       bool
	Interrupted bool
}
