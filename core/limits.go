package core

import "github.com/aperturerobotics/isojs/compiler"

// Limits configures compile-time and per-run resource limits. Nil fields use defaults.
type Limits struct {
	// TimeoutMs is the run's wall clock timeout in milliseconds.
	TimeoutMs *uint64
	// MaxHeapBytes is the heap size cap in bytes.
	MaxHeapBytes *uint64
	// MaxValueDepth is the deepest nesting allowed in a value crossing to the
	// host.
	MaxValueDepth *uint32
	// MaxSourceBytes caps source size accepted by Compile; defaults to DefaultMaxSourceBytes.
	MaxSourceBytes *int
}

// checkSource reports a DiagnosticResourceLimit when source exceeds the configured size cap.
func (l Limits) checkSource(source string) *Diagnostic {
	// Take the configured cap, or the default when unset.
	limit := DefaultMaxSourceBytes
	if l.MaxSourceBytes != nil {
		limit = *l.MaxSourceBytes
	}

	// Refuse past the cap with the compiler's message.
	cerr := compiler.CheckSourceSize(source, limit)
	if cerr == nil {
		return nil
	}
	return &Diagnostic{Kind: DiagnosticResourceLimit, Message: cerr.Message}
}
