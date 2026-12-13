package sessions

import (
	"time"
)

// SliceMeter tracks per-slice execution time.
type SliceMeter struct {
	StartedAt time.Time
}
