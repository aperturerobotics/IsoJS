package providers

import (
	"sync"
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
