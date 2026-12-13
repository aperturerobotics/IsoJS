package core

import (
	"fmt"
)

// Limits configures compile-time and per-run resource limits. Nil fields use defaults.
type Limits struct {
	TimeoutMs     *uint64
	MaxHeapBytes  *uint64
	MaxValueDepth *uint32
	// MaxSourceBytes caps source size accepted by Compile; defaults to DefaultMaxSourceBytes.
	MaxSourceBytes *int
}

// checkSource reports a DiagnosticResourceLimit when source exceeds the configured size cap.
func (l Limits) checkSource(source, name string) *Diagnostic {
	limit := DefaultMaxSourceBytes
	if l.MaxSourceBytes != nil {
		limit = *l.MaxSourceBytes
	}
	if len(source) <= limit {
		return nil
	}
	return &Diagnostic{
		Kind:    DiagnosticResourceLimit,
		Message: fmt.Sprintf("source %q exceeds max source bytes (%d > %d)", name, len(source), limit),
	}
}
