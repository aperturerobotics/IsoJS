package vm

import (
	"time"
)

// SliceState tracks continuous execution time without awaiting for Limits.SliceMS.
type SliceState struct {
	Start   time.Time
	Elapsed time.Duration
	Paused  bool
}
