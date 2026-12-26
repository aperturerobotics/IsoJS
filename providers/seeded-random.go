package providers

import (
	"sync/atomic"
)

// SeededRandom is a deterministic, goroutine-safe pseudo-random number
// generator using SplitMix64.
type SeededRandom struct {
	state atomic.Uint64
}

// NewSeededRandom creates a deterministic generator initialized with seed.
func NewSeededRandom(seed uint64) *SeededRandom {
	r := &SeededRandom{}
	r.state.Store(seed)
	return r
}

// NextUint64 advances the generator and returns the next 64-bit unsigned value.
func (r *SeededRandom) NextUint64() uint64 {
	// Advance the internal state atomically and apply SplitMix64 bit-mixing.
	z := r.state.Add(splitMixIncrement)
	z = (z ^ (z >> splitMixShift1)) * splitMixMul1
	z = (z ^ (z >> splitMixShift2)) * splitMixMul2
	return z ^ (z >> splitMixShift3)
}

// NextFloat64 returns a deterministic value uniformly distributed in [0, 1).
func (r *SeededRandom) NextFloat64() (float64, error) {
	// Use the top 53 bits to produce an exact IEEE-754 float64 in [0, 1).
	return float64(r.NextUint64()>>float53Shift) * float53Scale, nil
}
