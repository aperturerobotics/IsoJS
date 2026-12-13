package host

// ErrorInfo records where an error object failed, for its stack.
type ErrorInfo struct {
	// Kind is the failure's diagnostic kind.
	Kind DiagnosticKind
	// Offset and Source locate the failure, when HasOffset.
	Offset uint32
	// HasOffset reports that Offset and Source are set.
	HasOffset bool
	// Source is the source index of the failure.
	Source uint32
	// Trace is the stack lines located for it, when HasTrace.
	Trace string
	// HasTrace reports that Trace is set.
	HasTrace bool
	// Host marks a failure a host function made.
	Host bool
}
