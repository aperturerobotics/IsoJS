package foundation

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"sync"
)

const (
	// SplitMix64 golden-ratio increment and mixing multipliers.
	splitMixIncrement uint64 = 0x9e3779b97f4a7c15
	splitMixMul1      uint64 = 0xbf58476d1ce4e5b9
	splitMixMul2      uint64 = 0x94d049bb133111eb

	// Scale factor converting a 53-bit integer to a float64 in [0, 1).
	float53Scale = 1.0 / float64(uint64(1)<<53)
)

// ClockProvider supplies wall-clock time and local time zone offsets to a runtime.
type ClockProvider interface {
	// NowMs returns the current wall-clock time in milliseconds since the Unix epoch.
	NowMs() (float64, error)
	// UTCOffsetMs returns the local time zone offset in milliseconds east of UTC
	// at utcMs and its designation (such as "UTC" or "PST").
	UTCOffsetMs(utcMs float64) (float64, string)
}

// SystemClock reads wall-clock time and local time zone offsets from the host OS.
type SystemClock struct{}

// NowMs returns the current host OS time in milliseconds since the Unix epoch.
func (SystemClock) NowMs() (float64, error) {
	return SystemNowMs(), nil
}

// UTCOffsetMs returns the host OS local time zone offset and designation at utcMs.
func (SystemClock) UTCOffsetMs(utcMs float64) (float64, string) {
	return SystemUTCOffsetMs(utcMs)
}

// FixedClock always returns a fixed instant and time zone, making time deterministic.
type FixedClock struct {
	nowMs       float64
	offsetMs    float64
	designation string
}

// FixedClockUTC constructs a FixedClock at ms milliseconds since the Unix epoch in UTC.
func FixedClockUTC(ms float64) FixedClock {
	return FixedClock{
		nowMs:       ms,
		offsetMs:    0,
		designation: "UTC",
	}
}

// FixedClockWithOffset constructs a FixedClock at ms milliseconds since the Unix epoch
// with the given UTC offset (east of UTC positive) and zone designation.
func FixedClockWithOffset(ms float64, offsetMs float64, designation string) FixedClock {
	return FixedClock{
		nowMs:       ms,
		offsetMs:    offsetMs,
		designation: designation,
	}
}

// NowMs returns the fixed timestamp.
func (c FixedClock) NowMs() (float64, error) {
	return c.nowMs, nil
}

// UTCOffsetMs returns the fixed offset and designation.
func (c FixedClock) UTCOffsetMs(_ float64) (float64, string) {
	return c.offsetMs, c.designation
}

// DisabledClock refuses every read of the current time while keeping UTC for
// time zone queries so deterministic date operations continue to work.
type DisabledClock struct {
	message string
}

// NewDisabledClock constructs a DisabledClock whose NowMs calls fail with message.
func NewDisabledClock(message string) DisabledClock {
	return DisabledClock{message: message}
}

// NowMs always fails with the configured error message.
func (c DisabledClock) NowMs() (float64, error) {
	return 0, errors.New(c.message)
}

// UTCOffsetMs always returns UTC (0, "UTC").
func (DisabledClock) UTCOffsetMs(_ float64) (float64, string) {
	return 0, "UTC"
}

// RandomProvider supplies random bytes and floats in [0, 1) to a runtime.
type RandomProvider interface {
	// FillBytes fills out with random bytes.
	FillBytes(out []byte) error
	// NextFloat64 returns a uniform float64 in [0, 1) derived from 8 random bytes.
	NextFloat64() (float64, error)
}

// float64FromRandomBytes converts 8 little-endian bytes to a uniform float64 in [0, 1)
// using the high 53 bits.
func float64FromRandomBytes(b [8]byte) float64 {
	return float64(binary.LittleEndian.Uint64(b[:])>>11) * float53Scale
}

// SystemRandom reads cryptographically secure random bytes from the host OS.
type SystemRandom struct{}

// FillBytes fills out using crypto/rand.
func (SystemRandom) FillBytes(out []byte) error {
	_, err := rand.Read(out)
	return err
}

// NextFloat64 returns a uniform float64 in [0, 1) from OS random bytes.
func (r SystemRandom) NextFloat64() (float64, error) {
	var buf [8]byte
	if err := r.FillBytes(buf[:]); err != nil {
		return 0, err
	}
	return float64FromRandomBytes(buf), nil
}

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

// splitMix64Next advances state and returns the next 64-bit SplitMix64 output.
func splitMix64Next(state *uint64) uint64 {
	// Apply the standard SplitMix64 Weyl sequence step and finalizer avalanche.
	*state += splitMixIncrement
	z := *state
	z = (z ^ (z >> 30)) * splitMixMul1
	z = (z ^ (z >> 27)) * splitMixMul2
	return z ^ (z >> 31)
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

// DisabledRandom refuses every randomness request with a configured error message.
type DisabledRandom struct {
	message string
}

// NewDisabledRandom constructs a DisabledRandom whose calls fail with message.
func NewDisabledRandom(message string) DisabledRandom {
	return DisabledRandom{message: message}
}

// FillBytes always fails with the configured error message.
func (r DisabledRandom) FillBytes(_ []byte) error {
	return errors.New(r.message)
}

// NextFloat64 always fails with the configured error message.
func (r DisabledRandom) NextFloat64() (float64, error) {
	return 0, errors.New(r.message)
}
