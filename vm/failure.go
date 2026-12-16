package vm

// Failure stores diagnostic metadata attached to an error object.
type Failure struct {
	// Kind is the diagnostic kind.
	Kind DiagnosticKind
	// Name is the host's kind name when Kind is DiagnosticHost.
	Name string
	// Message is the failure text.
	Message string
	// Offset is the source offset the failure points at, or nil when unknown.
	Offset *uint32
	// Source is the id of the source the offset belongs to.
	Source uint32
	// Host reports whether the host raised the failure.
	Host bool
	// Trace is the stack trace line recorded for the failure.
	Trace string
	// Site is the part of the raising instruction's member expression the
	// failure points at (see atSite).
	Site FailureSite
}
