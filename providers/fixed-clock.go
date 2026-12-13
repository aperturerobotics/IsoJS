package providers

import (
	"sync"
)

// FixedClock returns a deterministic timestamp that can be explicitly set or
// advanced by the host.
type FixedClock struct {
	mu     sync.RWMutex
	millis int64
}

// NewFixedClock creates a FixedClock initialized to the given Unix millisecond
// timestamp.
func NewFixedClock(millis int64) *FixedClock {
	return &FixedClock{millis: millis}
}

// NowMillis returns the fixed timestamp in Unix milliseconds.
func (c *FixedClock) NowMillis() (int64, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.millis, nil
}

// Set replaces the fixed timestamp with millis.
func (c *FixedClock) Set(millis int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.millis = millis
}

// Advance adds deltaMillis to the fixed timestamp and returns the new value.
func (c *FixedClock) Advance(deltaMillis int64) int64 {
	// Update the stored timestamp atomically under the write lock.
	c.mu.Lock()
	defer c.mu.Unlock()
	c.millis += deltaMillis
	return c.millis
}
