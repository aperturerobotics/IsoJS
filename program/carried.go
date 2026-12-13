package program

import (
	"time"
)

// Carried stores carried timing budgets across suspend/resume boundaries.
type Carried struct {
	// WaitElapsed is the wall time spent waiting.
	WaitElapsed time.Duration
	// SliceUsed is the time slice used.
	SliceUsed time.Duration
}
