package vm

// Settlement represents the outcome of an asynchronous host task.
type Settlement struct {
	// Value is the result of a task that succeeded.
	Value Value
	// Err is the thrown value of a task that failed.
	Err Value
	// IsErr reports whether the task failed.
	IsErr bool
	// Interrupted marks a task that ended because the run was interrupted.
	Interrupted bool
}
