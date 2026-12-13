package foundation

// DiagnosticKind classifies a diagnostic as either a built-in language kind
// or a host-defined kind identified by name.
type DiagnosticKind struct {
	code     diagnosticCode
	hostName string
}

// Name returns the canonical string name of the diagnostic kind.
func (k DiagnosticKind) Name() string {
	// Return the built-in kind name or the custom host name.
	switch k.code {
	case diagParseError:
		return "ParseError"
	case diagUnsupportedSyntax:
		return "UnsupportedSyntax"
	case diagInvalidDataValue:
		return "InvalidDataValue"
	case diagTimeoutExceeded:
		return "TimeoutExceeded"
	case diagSliceExceeded:
		return "SliceExceeded"
	case diagMemoryLimitExceeded:
		return "MemoryLimitExceeded"
	case diagStepExceeded:
		return "StepExceeded"
	case diagExecutionFailure:
		return "ExecutionFailure"
	case diagTruncated:
		return "Truncated"
	default:
		return k.hostName
	}
}

// String implements fmt.Stringer by returning Name.
func (k DiagnosticKind) String() string {
	return k.Name()
}

// IsHost reports whether k is a host-defined diagnostic kind.
func (k DiagnosticKind) IsHost() bool {
	return k.code == diagHost
}
