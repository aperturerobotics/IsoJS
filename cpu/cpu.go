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
	HasFrom   bool
	FromUsed  time.Duration
	FromTotal time.Duration
	HasWall   bool
	Wall      time.Time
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

// Carried holds non-active timing totals saved alongside a suspended run so
// that resuming continues from prior usage rather than zero.
type Carried struct {
	Stretch      time.Duration
	StretchTotal time.Duration
	Total        time.Duration
	Waited       time.Duration
}

type mark struct {
	cpu  time.Duration
	wall time.Time
}

// Meter tracks a run's thread CPU usage excluding synchronous host calls,
// total thread CPU usage including host calls, and wall-clock host wait time.
type Meter struct {
	used      time.Duration
	total     time.Duration
	hasMark   bool
	mark      mark
	host      time.Duration
	waited    time.Duration
	hasWait   bool
	waitSince time.Time

	// Armed records when the timer last armed for a host wait will fire.
	Armed *time.Time
}

// NewMeter returns an unstarted Meter with zero accumulated time.
func NewMeter() *Meter {
	return &Meter{}
}

// Reset restores the meter to a fresh unstarted state in place.
func (m *Meter) Reset() {
	*m = Meter{}
}

// IsActive reports whether an execution stretch is currently active.
func (m *Meter) IsActive() bool {
	return m.hasMark
}

// Used returns accumulated CPU time without host calls as of the last fold.
func (m *Meter) Used() time.Duration {
	return m.used
}

// Total returns accumulated CPU time including host calls as of the last fold.
func (m *Meter) Total() time.Duration {
	return m.total
}

// Start seeds the meter with previously used CPU time and carried totals from
// a resumed run.
func (m *Meter) Start(used time.Duration, carried Carried) {
	m.used = used
	m.total = carried.Total
	m.waited = carried.Waited
}

// EnterAt begins an execution stretch using an already-sampled wall-clock
// timestamp, ending any wait in progress.
func (m *Meter) EnterAt(now time.Time) {
	if m.hasWait {
		m.waited += saturatingSubTime(now, m.waitSince)
		m.hasWait = false
		m.waitSince = time.Time{}
	}
	if !m.hasMark {
		m.host = 0
		if cpuNow, ok := ThreadClockNow(); ok {
			m.hasMark = true
			m.mark = mark{cpu: cpuNow, wall: now}
		}
	}
}

// Enter begins an execution stretch on the calling thread and ends any wait.
func (m *Meter) Enter() {
	m.EnterAt(WallNow())
}

// Leave ends the active stretch on the calling thread. When waiting is true,
// wall-clock wait accounting begins immediately.
func (m *Meter) Leave(waiting bool) {
	m.fold()
	m.hasMark = false
	m.mark = mark{}
	if waiting {
		m.hasWait = true
		m.waitSince = WallNow()
	}
}

// Host records the wall-clock duration of a synchronous host call so it can be
// excluded from the program's own CPU time on the next fold.
func (m *Meter) Host(wall time.Duration) {
	if wall > 0 {
		m.host += wall
	}
}

func (m *Meter) fold() {
	if !m.hasMark {
		return
	}
	// Fold elapsed CPU time since the last mark, subtracting host wall time.
	now, ok := ThreadClockNow()
	if !ok {
		return
	}
	spent := saturatingSubDuration(now, m.mark.cpu)
	m.used += saturatingSubDuration(spent, m.host)
	m.total += spent
	m.host = 0
	m.mark.cpu = now
	m.mark.wall = WallNow()
}

// Read folds the active stretch and returns CPU time without host calls and
// total CPU time with host calls.
func (m *Meter) Read() (used, total time.Duration) {
	m.fold()
	return m.used, m.total
}

// Totals folds the active stretch and returns CPU time without host calls,
// total CPU time with host calls, and wall-clock host wait time.
func (m *Meter) Totals() (used, total, waited time.Duration) {
	m.fold()
	return m.used, m.total, m.waited
}

// Waited adds wall-clock wait time spent blocking on the host.
func (m *Meter) Waited(wait time.Duration) {
	if wait > 0 {
		m.waited += wait
	}
}

// WaitLeft returns how much longer the run may wait on host calls under limit.
func (m *Meter) WaitLeft(limit time.Duration) time.Duration {
	backstop := saturatingMulDuration(limit, WaitBackstop)
	return saturatingSubDuration(backstop, m.waited)
}

// Over reports whether the run has exceeded limit in CPU time, or exceeded the
// backstop in total CPU time or host-wait wall time. It avoids sampling the
// thread clock when elapsed wall time cannot possibly cross either threshold.
func (m *Meter) Over(limit time.Duration) bool {
	if m.WaitLeft(limit) == 0 {
		return true
	}
	backstop := saturatingMulDuration(limit, WaitBackstop)
	if m.hasMark {
		passed := saturatingSubTime(WallNow(), m.mark.wall)
		if saturatingAddDuration(m.used, passed) < limit && saturatingAddDuration(m.total, passed) < backstop {
			return false
		}
	}
	used, total := m.Read()
	return used >= limit || total >= backstop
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
