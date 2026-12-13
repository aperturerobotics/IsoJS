package program

// TaskResult pairs a promise/task identifier with its Settlement.
type TaskResult struct {
	// PromiseID identifies the promise the task settles.
	PromiseID uint64
	// Settlement is how the task settled.
	Settlement Settlement
}
