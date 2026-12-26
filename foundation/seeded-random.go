package foundation

import (
	"encoding/binary"
	"sync/atomic"
)

// SeededRandom produces deterministic random bytes from a 64-bit seed using SplitMix64.
// It must not be copied after creation.
type SeededRandom struct {
	state atomic.Uint64
}

// NewSeededRandom constructs a SeededRandom initialized with seed.
func NewSeededRandom(seed uint64) *SeededRandom {
	r := &SeededRandom{}
	r.state.Store(seed)
	return r
}

// FillBytes fills out with deterministic little-endian SplitMix64 bytes.
func (r *SeededRandom) FillBytes(out []byte) error {
	if len(out) == 0 {
		return nil
	}
	// Reserve one SplitMix64 step per 8-byte chunk atomically, then emit directly.
	words := uint64((len(out) + 7) / 8)
	end := r.state.Add(words * splitMixIncrement)
	cur := end - words*splitMixIncrement
	for len(out) >= 8 {
		binary.LittleEndian.PutUint64(out, splitMix64Next(&cur))
		out = out[8:]
	}
	if len(out) > 0 {
		var buf [8]byte
		binary.LittleEndian.PutUint64(buf[:], splitMix64Next(&cur))
		copy(out, buf[:])
	}
	return nil
}

// NextFloat64 returns a deterministic float64 in [0, 1) from the next SplitMix64 word.
func (r *SeededRandom) NextFloat64() (float64, error) {
	z := r.state.Add(splitMixIncrement)
	z = (z ^ (z >> 30)) * splitMixMul1
	z = (z ^ (z >> 27)) * splitMixMul2
	v := z ^ (z >> 31)
	return float64(v>>11) * float53Scale, nil
}
