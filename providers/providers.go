// Package providers defines pluggable clock and randomness sources for
// IsoJS runtimes.
package providers

import (
	"errors"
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

// NextFloat64 always returns ErrRandomDisabled.
func (DisabledRandom) NextFloat64() (float64, error) {
	return 0, ErrRandomDisabled
}
