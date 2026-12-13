package runtime

import (
	"errors"
	"fmt"
)

// Limits configures per-run execution budgets.
type Limits struct {
	TimeoutMS      *uint64
	MaxHeapBytes   *uint64
	MaxSourceBytes *uint64
	MaxSteps       *uint64
	MaxValueDepth  *uint32
	SliceMS        *uint64
}

// Validate checks that all configured limits are within valid ranges.
func (l Limits) Validate() error {
	// Reject zero budgets and out-of-range nesting depth limits.
	if l.TimeoutMS != nil && *l.TimeoutMS == 0 {
		return errors.New("timeout_ms must be greater than 0")
	}
	if l.MaxHeapBytes != nil && *l.MaxHeapBytes == 0 {
		return errors.New("max_heap_bytes must be greater than 0")
	}
	if l.MaxSourceBytes != nil && *l.MaxSourceBytes == 0 {
		return errors.New("max_source_bytes must be greater than 0")
	}
	if l.MaxSteps != nil && *l.MaxSteps == 0 {
		return errors.New("max_steps must be greater than 0")
	}
	if l.MaxValueDepth != nil && (*l.MaxValueDepth == 0 || *l.MaxValueDepth > MaxValueDepthLimit) {
		return fmt.Errorf("max_value_depth must be between 1 and %d", MaxValueDepthLimit)
	}
	return nil
}
