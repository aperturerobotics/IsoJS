package program

import (
	"time"
)

// OffloadState tracks compute offload deadlines and triggers.
type OffloadState struct {
	// At is when the offload becomes due, or nil when none is pending.
	At *time.Time
	// Due reports whether the offload is due.
	Due bool
}
