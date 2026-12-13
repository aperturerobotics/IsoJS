package foundation

import (
	"crypto/rand"
	"encoding/binary"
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

// FillBytes fills out using crypto/rand.
func (SystemRandom) FillBytes(out []byte) error {
	_, err := rand.Read(out)
	return err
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
