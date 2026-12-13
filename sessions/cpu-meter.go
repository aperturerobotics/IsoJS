package sessions

import (
	"time"
)

// CPUMeter tracks per-entry CPU time.
type CPUMeter struct {
	// EnteredAt is when the current stretch of metering began.
	EnteredAt time.Time
	// Active is set while a stretch is being metered.
	Active bool
	// Total is the time accumulated by finished stretches.
	Total time.Duration
}

// Enter starts metering at the current time.
func (c *CPUMeter) Enter() {
	c.EnteredAt = time.Now()
	c.Active = true
}

// EnterAt starts metering at the given time.
func (c *CPUMeter) EnterAt(now time.Time) {
	c.EnteredAt = now
	c.Active = true
}

// Leave stops metering, adding the elapsed time to Total when accumulate is true.
func (c *CPUMeter) Leave(accumulate bool) {
	if c.Active && accumulate {
		c.Total += time.Since(c.EnteredAt)
	}
	c.Active = false
}

// Reset stops metering and clears the accumulated Total.
func (c *CPUMeter) Reset() {
	c.Active = false
	c.Total = 0
}
