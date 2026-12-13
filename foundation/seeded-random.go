package foundation

import (
	"encoding/binary"
	"sync"
)

// SeededRandom produces deterministic random bytes from a 64-bit seed using SplitMix64.
// It must not be copied after creation.
type SeededRandom struct {
	mu    sync.Mutex
	state uint64
}

// NewSeededRandom constructs a SeededRandom initialized with seed.
func NewSeededRandom(seed uint64) *SeededRandom {
	return &SeededRandom{state: seed}
}

// FillBytes fills out with deterministic little-endian SplitMix64 bytes.
func (r *SeededRandom) FillBytes(out []byte) error {
	// Serialize state updates and emit 8-byte little-endian chunks into out.
	r.mu.Lock()
	defer r.mu.Unlock()
	var buf [8]byte
	for len(out) > 0 {
		binary.LittleEndian.PutUint64(buf[:], splitMix64Next(&r.state))
		n := copy(out, buf[:])
		out = out[n:]
	}
	return nil
}

// NextFloat64 returns a deterministic float64 in [0, 1) from the next SplitMix64 word.
func (r *SeededRandom) NextFloat64() (float64, error) {
	r.mu.Lock()
	v := splitMix64Next(&r.state)
	r.mu.Unlock()
	return float64(v>>11) * float53Scale, nil
}
