package sessions

import (
	"time"
)

// SliceMeter tracks per-slice execution time.
type SliceMeter struct {
	// StartedAt is when the current slice began.
	StartedAt time.Time
}
