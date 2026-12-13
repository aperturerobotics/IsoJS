package program

import (
	"time"
)

// OffloadState tracks compute offload deadlines and triggers.
type OffloadState struct {
	At  *time.Time
	Due bool
}
