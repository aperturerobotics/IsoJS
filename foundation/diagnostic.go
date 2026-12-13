package foundation

const (
	// DefaultMaxSourceBytes is the default maximum source size (256 KiB).
	DefaultMaxSourceBytes = 256 * 1024

	// DefaultMaxValueDepth is the default maximum nesting depth for values crossing the host boundary.
	DefaultMaxValueDepth = 32

	// MaxValueDepthLimit is the maximum permitted value for Limits.MaxValueDepth.
	MaxValueDepthLimit = 1024
)

// Clock selects what a run's timeout and slice limits measure.
type Clock uint8

const (
	// ClockWall measures wall-clock time while the run is active, across resumes.
	ClockWall Clock = iota
	// ClockThreadCPU measures thread CPU time while the run executes, excluding host waits.
	ClockThreadCPU
)

type diagnosticCode uint8

const (
	diagParseError diagnosticCode = iota
	diagUnsupportedSyntax
	diagInvalidDataValue
	diagTimeoutExceeded
	diagSliceExceeded
	diagMemoryLimitExceeded
	diagStepExceeded
	diagExecutionFailure
	diagTruncated
	diagHost
)

var (
	DiagnosticParseError          = DiagnosticKind{code: diagParseError}
	DiagnosticUnsupportedSyntax   = DiagnosticKind{code: diagUnsupportedSyntax}
	DiagnosticInvalidDataValue    = DiagnosticKind{code: diagInvalidDataValue}
	DiagnosticTimeoutExceeded     = DiagnosticKind{code: diagTimeoutExceeded}
	DiagnosticSliceExceeded       = DiagnosticKind{code: diagSliceExceeded}
	DiagnosticMemoryLimitExceeded = DiagnosticKind{code: diagMemoryLimitExceeded}
	DiagnosticStepExceeded        = DiagnosticKind{code: diagStepExceeded}
	DiagnosticExecutionFailure    = DiagnosticKind{code: diagExecutionFailure}
	DiagnosticTruncated           = DiagnosticKind{code: diagTruncated}
)

// HostDiagnosticKind constructs a host-defined diagnostic kind with the given name.
func HostDiagnosticKind(name string) DiagnosticKind {
	return DiagnosticKind{code: diagHost, hostName: name}
}

// NamedDiagnosticKind returns the built-in DiagnosticKind matching name,
// or a host DiagnosticKind if name is not a built-in kind.
func NamedDiagnosticKind(name string) DiagnosticKind {
	// Map each canonical built-in kind name to its constant; fall back to host kind.
	switch name {
	case "ParseError":
		return DiagnosticParseError
	case "UnsupportedSyntax":
		return DiagnosticUnsupportedSyntax
	case "InvalidDataValue":
		return DiagnosticInvalidDataValue
	case "TimeoutExceeded":
		return DiagnosticTimeoutExceeded
	case "SliceExceeded":
		return DiagnosticSliceExceeded
	case "MemoryLimitExceeded":
		return DiagnosticMemoryLimitExceeded
	case "StepExceeded":
		return DiagnosticStepExceeded
	case "ExecutionFailure":
		return DiagnosticExecutionFailure
	case "Truncated":
		return DiagnosticTruncated
	default:
		return HostDiagnosticKind(name)
	}
}

// Diagnostic represents a program failure or warning, keeping message and
// suggestion text intact including unpaired UTF-16 surrogates.
type Diagnostic struct {
	Kind        DiagnosticKind
	Message     HostString
	Location    *Location
	Suggestions []HostString
}

// MessageLossy returns the diagnostic message as valid UTF-8, replacing
// unpaired surrogates with U+FFFD.
func (d Diagnostic) MessageLossy() string {
	return d.Message.ToStringLossy()
}

// SuggestionsLossy returns the diagnostic suggestions as valid UTF-8 strings,
// replacing unpaired surrogates with U+FFFD.
func (d Diagnostic) SuggestionsLossy() []string {
	// Convert each suggestion with lossy UTF-8 decoding.
	out := make([]string, len(d.Suggestions))
	for i, s := range d.Suggestions {
		out[i] = s.ToStringLossy()
	}
	return out
}

// Error implements the error interface.
func (Interrupted) Error() string {
	return "The run was interrupted."
}
