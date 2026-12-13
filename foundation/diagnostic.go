package foundation

import "fmt"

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

// Limits bounds a run's execution time, output, reachable heap, value depth,
// source size, compute slice, and step count.
type Limits struct {
	TimeoutMs      *uint64
	MaxOutputBytes *int
	MaxHeapBytes   *uint64
	MaxValueDepth  *int
	MaxSourceBytes *int
	Clock          Clock
	SliceMs        *uint64
	MaxSteps       *uint64
}

// SourceLimit returns the effective maximum source length in bytes.
func (l Limits) SourceLimit() int {
	if l.MaxSourceBytes != nil {
		return *l.MaxSourceBytes
	}
	return DefaultMaxSourceBytes
}

// Validate checks that all configured limits are within their valid ranges.
func (l Limits) Validate() error {
	// Reject zero timeouts and zero heap limits.
	if l.TimeoutMs != nil && *l.TimeoutMs == 0 {
		return fmt.Errorf("timeoutMs must be a safe integer greater than or equal to 1.")
	}
	if l.MaxHeapBytes != nil && *l.MaxHeapBytes == 0 {
		return fmt.Errorf("maxHeapBytes must be a safe integer greater than or equal to 1.")
	}

	// Enforce bounds on value depth, source length, and step count.
	if l.MaxValueDepth != nil && (*l.MaxValueDepth < 1 || *l.MaxValueDepth > MaxValueDepthLimit) {
		return fmt.Errorf("maxValueDepth must be an integer from 1 to %d.", MaxValueDepthLimit)
	}
	if l.MaxSourceBytes != nil && *l.MaxSourceBytes < 1 {
		return fmt.Errorf("max_source_bytes must be at least 1.")
	}
	if l.MaxSteps != nil && *l.MaxSteps == 0 {
		return fmt.Errorf("max_steps must be at least 1.")
	}
	return nil
}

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

// DiagnosticKind classifies a diagnostic as either a built-in language kind
// or a host-defined kind identified by name.
type DiagnosticKind struct {
	code     diagnosticCode
	hostName string
}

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

// Location holds a 1-based line and column in program source.
type Location struct {
	Line   uint32
	Column uint32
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

// Interrupted indicates a run was interrupted by a host call instead of
// completing with an outcome.
type Interrupted struct{}

// Error implements the error interface.
func (Interrupted) Error() string {
	return "The run was interrupted."
}
