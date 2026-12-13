package program

import (
	"time"
)

// Carried stores carried timing budgets across suspend/resume boundaries.
type Carried struct {
	WaitElapsed time.Duration
	SliceUsed   time.Duration
}
