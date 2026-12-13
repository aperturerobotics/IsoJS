package run

// IterResult is what resuming a generator from native code gave: its value and whether it finished.
type IterResult struct {
	// Value is the value the generator produced or returned.
	Value Value
	// Done is true when the generator finished.
	Done bool
}
