package sessions

import (
	"errors"
)

// Limits configures per-run and per-entry execution budgets.
type Limits struct {
	TimeoutMs      *uint64
	SliceMs        *uint64
	MaxHeapBytes   *uint64
	MaxSourceBytes *int
	MaxSteps       *uint64
	Clock          Clock
}

// Validate checks that the configured limits are internally consistent.
func (l Limits) Validate() error {
	// Reject zero or negative limits that would immediately fail execution.
	if l.TimeoutMs != nil && *l.TimeoutMs == 0 {
		return errors.New("timeout_ms must be greater than zero")
	}
	if l.SliceMs != nil && *l.SliceMs == 0 {
		return errors.New("slice_ms must be greater than zero")
	}
	if l.MaxHeapBytes != nil && *l.MaxHeapBytes == 0 {
		return errors.New("max_heap_bytes must be greater than zero")
	}
	if l.MaxSourceBytes != nil && *l.MaxSourceBytes <= 0 {
		return errors.New("max_source_bytes must be greater than zero")
	}
	return nil
}

// SourceLimit returns the maximum allowed module source size in bytes (0 means unlimited).
func (l Limits) SourceLimit() int {
	if l.MaxSourceBytes == nil {
		return 0
	}
	return *l.MaxSourceBytes
}
