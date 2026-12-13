package run

// ErrorFailure is a structured failure an Error object carries from the VM or a host.
type ErrorFailure struct {
	Kind    DiagnosticKind
	Message string
	Source  uint32
	Offset  *uint32
	Trace   *string
	Host    bool
}
