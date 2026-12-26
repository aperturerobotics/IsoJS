package foundation

import (
	"errors"
	"strconv"
)

var (
	errTimeoutMsInvalid      = errors.New("timeoutMs must be a safe integer greater than or equal to 1.")
	errMaxHeapBytesInvalid   = errors.New("maxHeapBytes must be a safe integer greater than or equal to 1.")
	errMaxValueDepthInvalid  = errors.New("maxValueDepth must be an integer from 1 to " + strconv.Itoa(MaxValueDepthLimit) + ".")
	errMaxSourceBytesInvalid = errors.New("max_source_bytes must be at least 1.")
	errMaxStepsInvalid       = errors.New("max_steps must be at least 1.")
)

// Limits bounds a run's execution time, output, reachable heap, value depth,
// source size, compute slice, and step count.
type Limits struct {
	// TimeoutMs is the wall clock budget in milliseconds, or nil for none.
	TimeoutMs *uint64
	// MaxOutputBytes is the output size cap in bytes, or nil for none.
	MaxOutputBytes *int
	// MaxHeapBytes is the heap size cap in bytes, or nil for none.
	MaxHeapBytes *uint64
	// MaxValueDepth is the nesting depth cap for data values, or nil for none.
	MaxValueDepth *int
	// MaxSourceBytes is the source size cap in bytes, or nil for none.
	MaxSourceBytes *int
	// Clock supplies time for the limits.
	Clock Clock
	// SliceMs is the time slice in milliseconds, or nil for none.
	SliceMs *uint64
	// MaxSteps is the step budget, or nil for none.
	MaxSteps *uint64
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
		return errTimeoutMsInvalid
	}
	if l.MaxHeapBytes != nil && *l.MaxHeapBytes == 0 {
		return errMaxHeapBytesInvalid
	}

	// Enforce bounds on value depth, source length, and step count.
	if l.MaxValueDepth != nil && (*l.MaxValueDepth < 1 || *l.MaxValueDepth > MaxValueDepthLimit) {
		return errMaxValueDepthInvalid
	}
	if l.MaxSourceBytes != nil && *l.MaxSourceBytes < 1 {
		return errMaxSourceBytesInvalid
	}
	if l.MaxSteps != nil && *l.MaxSteps == 0 {
		return errMaxStepsInvalid
	}
	return nil
}
