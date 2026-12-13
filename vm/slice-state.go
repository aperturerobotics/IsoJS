package vm

import (
	"time"
)

// SliceState tracks continuous execution time without awaiting for Limits.SliceMS.
type SliceState struct {
	// Start is when the stretch in progress began.
	Start time.Time
	// Elapsed is the time already counted for the stretch.
	Elapsed time.Duration
	// Paused reports that the run is waiting on the host, so the stretch is not
	// running.
	Paused bool
}
