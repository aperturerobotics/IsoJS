package foundation

import (
	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/vm"
)

const (
	// DefaultMaxSourceBytes is the default maximum source size, the
	// compiler's single default (256 KiB, as psychoscript).
	DefaultMaxSourceBytes = compiler.DefaultMaxSourceBytes

	// DefaultMaxValueDepth is the default maximum nesting depth for values crossing the host boundary.
	DefaultMaxValueDepth = vm.DefaultValueDepth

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
	// DiagnosticParseError reports source text that does not parse.
	DiagnosticParseError = DiagnosticKind{code: diagParseError}
	// DiagnosticUnsupportedSyntax reports source syntax the engine does not
	// support.
	DiagnosticUnsupportedSyntax = DiagnosticKind{code: diagUnsupportedSyntax}
	// DiagnosticInvalidDataValue reports a value that cannot cross as data.
	DiagnosticInvalidDataValue = DiagnosticKind{code: diagInvalidDataValue}
	// DiagnosticTimeoutExceeded reports a run that exceeded its timeout.
	DiagnosticTimeoutExceeded = DiagnosticKind{code: diagTimeoutExceeded}
	// DiagnosticSliceExceeded reports a run that exceeded its time slice.
	DiagnosticSliceExceeded = DiagnosticKind{code: diagSliceExceeded}
	// DiagnosticMemoryLimitExceeded reports a run that exceeded its memory limit.
	DiagnosticMemoryLimitExceeded = DiagnosticKind{code: diagMemoryLimitExceeded}
	// DiagnosticStepExceeded reports a run that exceeded its step limit.
	DiagnosticStepExceeded = DiagnosticKind{code: diagStepExceeded}
	// DiagnosticExecutionFailure reports a failure while executing the program.
	DiagnosticExecutionFailure = DiagnosticKind{code: diagExecutionFailure}
	// DiagnosticTruncated reports output that was cut short.
	DiagnosticTruncated = DiagnosticKind{code: diagTruncated}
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
	// Kind is the category of the diagnostic.
	Kind DiagnosticKind
	// Message is the human readable description.
	Message HostString
	// Location is where in the source the problem lies, or nil when unknown.
	Location *Location
	// Suggestions lists suggested fixes.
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
