package program

import (
	"time"
)

// SliceTracker tracks wall-clock compute slice accounting.
type SliceTracker struct {
	Wall *time.Duration
}
