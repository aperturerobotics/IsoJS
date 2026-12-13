package program

import (
	"time"
)

// CPUMeter tracks thread/compute CPU usage and wait deadlines.
type CPUMeter struct {
	Armed    *time.Time
	Active   time.Duration
	Carried  Carried
	InFlight bool
	WaitLeft func(limit time.Duration) time.Duration
}

// Start initializes the CPU meter with carried active time from prior runs.
func (c *CPUMeter) Start(activeBefore time.Duration, carried Carried) {
	c.Active = activeBefore
	c.Carried = carried
}

// Enter marks the start of an active execution stretch.
func (c *CPUMeter) Enter() {
	c.InFlight = true
}

// Leave marks the end of an active execution stretch.
func (c *CPUMeter) Leave(pending bool) {
	c.InFlight = false
	_ = pending
}

// RemainingWait returns the remaining wall-clock wait duration before timeout.
func (c *CPUMeter) RemainingWait(limit time.Duration) time.Duration {
	// Delegate to a custom wait calculator or clamp the remaining budget at zero.
	if c.WaitLeft != nil {
		return c.WaitLeft(limit)
	}
	left := limit - c.Active
	if left < 0 {
		return 0
	}
	return left
}
