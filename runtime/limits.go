package runtime

import (
	"errors"
	"math"
	"strconv"

	"github.com/aperturerobotics/isojs/compiler"
)

var (
	errTimeoutMSInvalid      = errors.New("timeout_ms must be greater than 0")
	errMaxHeapBytesInvalid   = errors.New("max_heap_bytes must be greater than 0")
	errMaxSourceBytesInvalid = errors.New("max_source_bytes must be greater than 0")
	errMaxStepsInvalid       = errors.New("max_steps must be greater than 0")
	errMaxValueDepthInvalid  = errors.New("max_value_depth must be between 1 and " + strconv.Itoa(MaxValueDepthLimit))
)

// Limits configures per-run execution budgets.
type Limits struct {
	// TimeoutMS is the wall clock budget in milliseconds, or nil for none.
	TimeoutMS *uint64
	// MaxHeapBytes is the heap size cap in bytes, or nil for none.
	MaxHeapBytes *uint64
	// MaxSourceBytes is the source size cap in bytes, or nil for the
	// compiler's default.
	MaxSourceBytes *uint64
	// MaxSteps is the step budget, or nil for none.
	MaxSteps *uint64
	// MaxValueDepth is the nesting depth cap for data values, or nil for none.
	MaxValueDepth *uint32
	// SliceMS is the time slice in milliseconds, or nil for none.
	SliceMS *uint64
}

// sourceLimit returns the source size cap, the compiler's default when unset.
func (l Limits) sourceLimit() int {
	if l.MaxSourceBytes == nil {
		return compiler.DefaultMaxSourceBytes
	}
	return int(min(*l.MaxSourceBytes, uint64(math.MaxInt)))
}

// Validate checks that all configured limits are within valid ranges.
func (l Limits) Validate() error {
	// Reject zero budgets and out-of-range nesting depth limits.
	if l.TimeoutMS != nil && *l.TimeoutMS == 0 {
		return errTimeoutMSInvalid
	}
	if l.MaxHeapBytes != nil && *l.MaxHeapBytes == 0 {
		return errMaxHeapBytesInvalid
	}
	if l.MaxSourceBytes != nil && *l.MaxSourceBytes == 0 {
		return errMaxSourceBytesInvalid
	}
	if l.MaxSteps != nil && *l.MaxSteps == 0 {
		return errMaxStepsInvalid
	}
	if l.MaxValueDepth != nil && (*l.MaxValueDepth == 0 || *l.MaxValueDepth > MaxValueDepthLimit) {
		return errMaxValueDepthInvalid
	}
	return nil
}
