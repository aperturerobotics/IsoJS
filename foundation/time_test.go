package foundation

import (
	"math"
	"testing"
	"time"
)

func TestTimeHelpersAndOffsetClamping(t *testing.T) {
	// UnixEpoch, Now, Since, and SystemNowMs return consistent time readings.
	if UnixEpoch.Unix() != 0 || UnixEpoch.Location() != time.UTC {
		t.Fatalf("UnixEpoch = %v", UnixEpoch)
	}
	start := Now()
	if Since(start) < 0 {
		t.Fatalf("Since(Now()) was negative")
	}
	if SystemNowMs() <= 0 {
		t.Fatalf("SystemNowMs() must be positive")
	}

	// ClampUTCOffsetMs handles NaN, infinities, and out-of-range finite values.
	if got := ClampUTCOffsetMs(math.NaN()); got != 0 {
		t.Fatalf("ClampUTCOffsetMs(NaN) = %v, want 0", got)
	}
	if got := ClampUTCOffsetMs(math.Inf(1)); got != 0 {
		t.Fatalf("ClampUTCOffsetMs(+Inf) = %v, want 0", got)
	}
	if got := ClampUTCOffsetMs(math.Inf(-1)); got != 0 {
		t.Fatalf("ClampUTCOffsetMs(-Inf) = %v, want 0", got)
	}
	if got := ClampUTCOffsetMs(99_000_000); got != maxUTCOffsetMs {
		t.Fatalf("ClampUTCOffsetMs(+99e6) = %v, want %v", got, maxUTCOffsetMs)
	}
	if got := ClampUTCOffsetMs(-99_000_000); got != -maxUTCOffsetMs {
		t.Fatalf("ClampUTCOffsetMs(-99e6) = %v, want %v", got, -maxUTCOffsetMs)
	}
	if got := ClampUTCOffsetMs(3_600_000); got != 3_600_000 {
		t.Fatalf("ClampUTCOffsetMs(3600000) = %v", got)
	}

	// SystemUTCOffsetMs falls back to UTC for non-finite and out-of-range timestamps.
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 1e20, -1e20} {
		off, name := SystemUTCOffsetMs(bad)
		if off != 0 || name != "UTC" {
			t.Fatalf("SystemUTCOffsetMs(%v) = (%v, %q), want (0, UTC)", bad, off, name)
		}
	}
}
