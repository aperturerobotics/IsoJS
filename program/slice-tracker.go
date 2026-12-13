package program

import (
	"time"
)

// SliceTracker tracks wall-clock compute slice accounting.
type SliceTracker struct {
	// Wall is the wall time of the current slice, or nil when none is running.
	Wall *time.Duration
}
