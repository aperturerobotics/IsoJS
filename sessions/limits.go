package sessions

import (
	"errors"
)

// Limits configures per-run and per-entry execution budgets.
type Limits struct {
	// TimeoutMs is the time one entry or run may take, in milliseconds, or nil for
	// no limit.
	TimeoutMs *uint64
	// SliceMs is the time one slice of execution may take, in milliseconds, or nil
	// for no limit.
	SliceMs *uint64
	// MaxHeapBytes is the most heap bytes a run may use, or nil for no limit.
	MaxHeapBytes *uint64
	// MaxSourceBytes is the longest module source accepted, or nil for no limit.
	MaxSourceBytes *int
	// MaxSteps is the most calls through Call an entry may make, or nil for no
	// limit.
	MaxSteps *uint64
	// Clock is how the timeouts are measured.
	Clock Clock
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
