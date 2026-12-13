package modules

import (
	"errors"
)

// Limits configures resource ceilings enforced while compiling and running modules.
type Limits struct {
	// MaxSourceBytes caps a program's source size; zero means DefaultMaxSourceBytes.
	MaxSourceBytes int
	// MaxHeapBytes is the heap ceiling, in bytes, for running modules.
	MaxHeapBytes uint64
}

// sourceLimit returns the source size limit l enforces.
func (l Limits) sourceLimit() int {
	if l.MaxSourceBytes > 0 {
		return l.MaxSourceBytes
	}
	return DefaultMaxSourceBytes
}

// Validate checks that limits are non-negative.
func (l Limits) Validate() error {
	if l.MaxSourceBytes < 0 {
		return errors.New("max source bytes must be non-negative")
	}
	return nil
}
