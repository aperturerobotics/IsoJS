package foundation

import (
	"math"
	"time"
)

// UnixEpoch is the Unix epoch instant (1970-01-01T00:00:00Z).
var UnixEpoch = time.Unix(0, 0).UTC()

// Now returns the current local time, carrying a monotonic clock reading.
func Now() time.Time {
	return time.Now()
}

// Since returns the elapsed duration since t using monotonic clock readings when available.
func Since(t time.Time) time.Duration {
	return time.Since(t)
}

// SystemNowMs returns the current wall-clock time in milliseconds since the Unix epoch.
func SystemNowMs() float64 {
	return float64(time.Now().UnixMilli())
}

// maxUTCOffsetMs is the maximum magnitude of a UTC offset in milliseconds (±18 hours).
const maxUTCOffsetMs = 64_800_000.0

// maxSafeTimeMs is the ECMAScript maximum representable time value (±8.64e15 ms).
const maxSafeTimeMs = 8.64e15

// ClampUTCOffsetMs normalizes a UTC offset in milliseconds: non-finite values
// become 0 (UTC), and finite values are clamped to ±18 hours.
func ClampUTCOffsetMs(offsetMs float64) float64 {
	// Treat NaN and infinities as UTC, then clamp finite offsets to ±18 hours.
	if math.IsNaN(offsetMs) || math.IsInf(offsetMs, 0) {
		return 0
	}
	if offsetMs > maxUTCOffsetMs {
		return maxUTCOffsetMs
	}
	if offsetMs < -maxUTCOffsetMs {
		return -maxUTCOffsetMs
	}
	return offsetMs
}

// SystemUTCOffsetMs returns the local time zone's offset from UTC at utcMs
// (milliseconds since Unix epoch, east of UTC positive) and its designation.
func SystemUTCOffsetMs(utcMs float64) (float64, string) {
	// Reject non-finite or out-of-range timestamps with UTC fallback.
	if math.IsNaN(utcMs) || math.IsInf(utcMs, 0) || utcMs > maxSafeTimeMs || utcMs < -maxSafeTimeMs {
		return 0, "UTC"
	}

	// Resolve the local zone name and offset at the requested instant.
	ms := int64(math.Floor(utcMs))
	local := time.UnixMilli(ms).In(time.Local)
	name, offsetSec := local.Zone()
	if name == "" {
		name = "UTC"
	}
	return ClampUTCOffsetMs(float64(offsetSec) * 1000.0), name
}
