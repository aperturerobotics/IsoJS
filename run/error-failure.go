package run

// ErrorFailure is a structured failure an Error object carries from the VM or a host.
type ErrorFailure struct {
	// Kind classifies the failure.
	Kind DiagnosticKind
	// Message is the error text.
	Message string
	// Source is the module source tag of the failing code, with 0 meaning the
	// program itself.
	Source uint32
	// Offset is the source offset of the failure, or nil when unknown.
	Offset *uint32
	// Trace is the stack trace text that replaces the one built from Source and
	// Offset, or nil.
	Trace *string
	// Host is true when a host call raised the error.
	Host bool
}
