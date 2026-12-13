package program

// TaskResult pairs a promise/task identifier with its Settlement.
type TaskResult struct {
	PromiseID  uint64
	Settlement Settlement
}
