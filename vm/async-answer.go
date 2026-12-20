package vm

// AsyncAnswer is the answer to an async generator request that has no
// promise: the body's outcome and whether the generator is done.
type AsyncAnswer struct {
	// Outcome is the yielded or returned value, or the thrown error.
	Outcome Res
	// Done reports a finished generator.
	Done bool
	// Set reports that the request was answered.
	Set bool
}
