// Package cpu implements per-run thread CPU time accounting, execution slice
// tracking, and host-wait backstops.
package cpu

import (
	"math"
	"time"

	"github.com/aperturerobotics/isojs/threadclock"
)

// SliceSlack is the fraction of a slice a stretch runs before its thread CPU
// time is sampled, avoiding clock reads on short stretches.
const SliceSlack uint32 = 16

// WaitBackstop is the multiplier applied to a timeout budget to cap total
// host-wait wall time and total thread CPU time including host calls.
const WaitBackstop uint32 = 10

// ThreadClockNow returns the current CPU time consumed by the calling thread,
// along with whether the reading succeeded. Tests may replace this hook to
// drive deterministic timing.
var ThreadClockNow = threadclock.CurrentNow

// WallNow returns the current monotonic wall-clock time. Tests may replace
// this hook to drive deterministic timing.
var WallNow = time.Now

// Slice tracks the execution stretch currently in progress under a slice limit.
// When HasWall is false, no stretch is active (the run is waiting on the host).
type Slice struct {
	// HasFrom reports whether FromUsed and FromTotal are set.
	HasFrom bool
	// FromUsed is the time used when the stretch began.
	FromUsed time.Duration
	// FromTotal is the accumulated total when the stretch began.
	FromTotal time.Duration
	// HasWall reports whether Wall is set, meaning a stretch is active.
	HasWall bool
	// Wall is the wall clock time at which the stretch began.
	Wall time.Time
}

// Reset clears the slice measurement baseline and sets the wall-clock start.
func (s *Slice) Reset(wall *time.Time) {
	// Clear prior CPU baseline and record the new wall start if active.
	s.HasFrom = false
	s.FromUsed = 0
	s.FromTotal = 0
	if wall != nil {
		s.HasWall = true
		s.Wall = *wall
	} else {
		s.HasWall = false
		s.Wall = time.Time{}
	}
}

type mark struct {
	cpu  time.Duration
	wall time.Time
}

func saturatingSubDuration(a, b time.Duration) time.Duration {
	if a <= b {
		return 0
	}
	return a - b
}

func saturatingAddDuration(a, b time.Duration) time.Duration {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func saturatingMulDuration(d time.Duration, mult uint32) time.Duration {
	// Multiply d by mult, clamping to MaxInt64 on overflow.
	if d <= 0 || mult == 0 {
		return 0
	}
	m := time.Duration(mult)
	if d > math.MaxInt64/m {
		return math.MaxInt64
	}
	return d * m
}

func saturatingSubTime(a, b time.Time) time.Duration {
	if !a.After(b) {
		return 0
	}
	return a.Sub(b)
}
