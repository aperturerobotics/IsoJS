package providers

import (
	"sync/atomic"
)

// FixedClock returns a deterministic timestamp that can be explicitly set or
// advanced by the host.
type FixedClock struct {
	millis atomic.Int64
}

// NewFixedClock creates a FixedClock initialized to the given Unix millisecond
// timestamp.
func NewFixedClock(millis int64) *FixedClock {
	c := &FixedClock{}
	c.millis.Store(millis)
	return c
}

// NowMillis returns the fixed timestamp in Unix milliseconds.
func (c *FixedClock) NowMillis() (int64, error) {
	return c.millis.Load(), nil
}

// Set replaces the fixed timestamp with millis.
func (c *FixedClock) Set(millis int64) {
	c.millis.Store(millis)
}

// Advance adds deltaMillis to the fixed timestamp and returns the new value.
func (c *FixedClock) Advance(deltaMillis int64) int64 {
	return c.millis.Add(deltaMillis)
}
