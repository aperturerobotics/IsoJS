package mobile

// RunOptions configures resource limits and line mapping for a single run. All limits are off by default.
type RunOptions struct {
	// TimeoutMs is the active time the run may take in milliseconds (at least 1).
	TimeoutMs *uint64
	// MaxOutputBytes caps the JSON or encoded byte length of the result.
	MaxOutputBytes *uint64
	// MaxHeapBytes caps the reachable heap size of the run.
	MaxHeapBytes *uint64
	// ProgramLines identifies the 1-based inclusive line range belonging to the user's program.
	ProgramLines *ProgramLines
}
