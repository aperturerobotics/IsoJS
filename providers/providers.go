// Package providers defines pluggable clock and randomness sources for
// IsoJS runtimes.
package providers

import (
	"errors"
	"sync"
	"time"
)

// ErrClockDisabled is returned by DisabledClock when a program attempts to read
// the current time.
var ErrClockDisabled = errors.New("clock provider is disabled")

// ErrRandomDisabled is returned by DisabledRandom when a program attempts to
// generate a random number.
var ErrRandomDisabled = errors.New("random provider is disabled")

// ClockProvider supplies timestamps in milliseconds since the Unix epoch.
type ClockProvider interface {
	// NowMillis returns the current time in Unix milliseconds.
	NowMillis() (int64, error)
}

// SystemClock reads wall-clock time from the host operating system.
type SystemClock struct{}

// NowMillis returns the current host time in Unix milliseconds.
func (SystemClock) NowMillis() (int64, error) {
	return time.Now().UnixMilli(), nil
}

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

// DisabledClock rejects all time queries with ErrClockDisabled.
type DisabledClock struct{}

// NowMillis always returns ErrClockDisabled.
func (DisabledClock) NowMillis() (int64, error) {
	return 0, ErrClockDisabled
}

// RandomProvider supplies uniform pseudo-random floating-point numbers in the
// half-open interval [0, 1).
type RandomProvider interface {
	// NextFloat64 returns a random value in [0, 1).
	NextFloat64() (float64, error)
}

// SplitMix64 constants for deterministic state initialization and mixing.
const (
	splitMixIncrement uint64 = 0x9e3779b97f4a7c15
	splitMixMul1      uint64 = 0xbf58476d1ce4e5b9
	splitMixMul2      uint64 = 0x94d049bb133111eb
	splitMixShift1           = 30
	splitMixShift2           = 27
	splitMixShift3           = 31
	float53Shift             = 11
	float53Scale             = 1.0 / (1 << 53)
)

// SeededRandom is a deterministic, goroutine-safe pseudo-random number
// generator using SplitMix64.
type SeededRandom struct {
	mu    sync.Mutex
	state uint64
}

// NewSeededRandom creates a deterministic generator initialized with seed.
func NewSeededRandom(seed uint64) *SeededRandom {
	return &SeededRandom{state: seed}
}

// NextUint64 advances the generator and returns the next 64-bit unsigned value.
func (r *SeededRandom) NextUint64() uint64 {
	// Advance the internal state and apply SplitMix64 bit-mixing.
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state += splitMixIncrement
	z := r.state
	z = (z ^ (z >> splitMixShift1)) * splitMixMul1
	z = (z ^ (z >> splitMixShift2)) * splitMixMul2
	return z ^ (z >> splitMixShift3)
}

// NextFloat64 returns a deterministic value uniformly distributed in [0, 1).
func (r *SeededRandom) NextFloat64() (float64, error) {
	// Use the top 53 bits to produce an exact IEEE-754 float64 in [0, 1).
	return float64(r.NextUint64()>>float53Shift) * float53Scale, nil
}

// DisabledRandom rejects all randomness requests with ErrRandomDisabled.
type DisabledRandom struct{}

// NextFloat64 always returns ErrRandomDisabled.
func (DisabledRandom) NextFloat64() (float64, error) {
	return 0, ErrRandomDisabled
}
