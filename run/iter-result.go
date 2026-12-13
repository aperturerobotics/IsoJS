package run

// IterResult is what resuming a generator from native code gave: its value and whether it finished.
type IterResult struct {
	Value Value
	Done  bool
}
