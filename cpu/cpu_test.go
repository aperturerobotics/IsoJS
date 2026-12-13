package cpu

import (
	"math"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/threadclock"
)

func withMockClocks(t *testing.T, initWall time.Time, initCPU time.Duration) (*time.Time, *time.Duration, *bool) {
	t.Helper()
	// Save and restore global clock hooks for deterministic tests.
	origWall := WallNow
	origCPU := ThreadClockNow
	t.Cleanup(func() {
		WallNow = origWall
		ThreadClockNow = origCPU
	})

	wall := initWall
	cpuNow := initCPU
	cpuOK := true
	WallNow = func() time.Time { return wall }
	ThreadClockNow = func() (time.Duration, bool) { return cpuNow, cpuOK }
	return &wall, &cpuNow, &cpuOK
}

func TestSliceReset(t *testing.T) {
	// Verify Reset clears prior CPU baselines and toggles HasWall.
	now := time.Unix(100, 0)
	s := Slice{
		HasFrom:   true,
		FromUsed:  5 * time.Millisecond,
		FromTotal: 9 * time.Millisecond,
	}
	s.Reset(&now)
	if s.HasFrom || s.FromUsed != 0 || s.FromTotal != 0 {
		t.Fatalf("expected from baseline cleared, got %+v", s)
	}
	if !s.HasWall || !s.Wall.Equal(now) {
		t.Fatalf("expected wall %v, got %+v", now, s)
	}

	s.Reset(nil)
	if s.HasWall || !s.Wall.IsZero() {
		t.Fatalf("expected nil wall to clear HasWall, got %+v", s)
	}
}

func TestMeterAccountingAndHostSubtraction(t *testing.T) {
	// Exercise Enter, Host subtraction, Leave(waiting), and subsequent Enter.
	wall, cpuNow, _ := withMockClocks(t, time.Unix(1000, 0), 10*time.Millisecond)
	m := NewMeter()
	if m.IsActive() {
		t.Fatal("new meter should not be active")
	}

	m.Start(2*time.Millisecond, Carried{
		Total:  3 * time.Millisecond,
		Waited: 4 * time.Millisecond,
	})
	if m.Used() != 2*time.Millisecond || m.Total() != 3*time.Millisecond {
		t.Fatalf("unexpected start totals: used=%v total=%v", m.Used(), m.Total())
	}

	m.Enter()
	if !m.IsActive() {
		t.Fatal("meter should be active after Enter")
	}

	// Simulate 10ms of CPU work including a 6ms synchronous host call.
	*cpuNow += 10 * time.Millisecond
	*wall = wall.Add(15 * time.Millisecond)
	m.Host(6 * time.Millisecond)

	used, total := m.Read()
	if used != 6*time.Millisecond || total != 13*time.Millisecond {
		t.Fatalf("expected used=6ms total=13ms, got used=%v total=%v", used, total)
	}

	// Host call longer than CPU spent should clamp program CPU delta to zero.
	*cpuNow += 2 * time.Millisecond
	m.Host(10 * time.Millisecond)
	m.Leave(true)
	if m.IsActive() {
		t.Fatal("meter should not be active after Leave")
	}

	// Advance wall time during host wait and re-enter.
	*wall = wall.Add(25 * time.Millisecond)
	m.Enter()
	used, total, waited := m.Totals()
	if used != 6*time.Millisecond || total != 15*time.Millisecond || waited != 29*time.Millisecond {
		t.Fatalf("unexpected totals: used=%v total=%v waited=%v", used, total, waited)
	}

	m.Reset()
	if m.IsActive() || m.Used() != 0 || m.Total() != 0 {
		t.Fatalf("reset did not clear meter: %+v", m)
	}
}

func TestMeterOverFastPathAndBackstops(t *testing.T) {
	// Verify Over skips thread clock reads when wall delta cannot cross limits.
	wall, cpuNow, _ := withMockClocks(t, time.Unix(2000, 0), 0)
	reads := 0
	origCPU := ThreadClockNow
	ThreadClockNow = func() (time.Duration, bool) {
		reads++
		return origCPU()
	}

	m := NewMeter()
	limit := 10 * time.Millisecond
	m.Enter() // reads = 1
	if reads != 1 {
		t.Fatalf("expected 1 clock read on Enter, got %d", reads)
	}

	*wall = wall.Add(5 * time.Millisecond)
	*cpuNow += 5 * time.Millisecond
	if m.Over(limit) {
		t.Fatal("should not be over when wall elapsed < limit")
	}
	if reads != 1 {
		t.Fatalf("expected fast path without clock read, got %d reads", reads)
	}

	// Crossing wall limit triggers a real CPU clock read.
	*wall = wall.Add(6 * time.Millisecond)
	if m.Over(limit) {
		t.Fatal("should not be over when actual CPU (5ms) < limit (10ms)")
	}
	if reads != 2 {
		t.Fatalf("expected clock read after wall crossed limit, got %d", reads)
	}

	// Crossing CPU limit returns true.
	*cpuNow += 5 * time.Millisecond
	*wall = wall.Add(5 * time.Millisecond)
	if !m.Over(limit) {
		t.Fatal("expected Over when CPU reached limit")
	}

	// Test wait backstop independently.
	m2 := NewMeter()
	m2.Waited(limit * time.Duration(WaitBackstop))
	if m2.WaitLeft(limit) != 0 {
		t.Fatalf("expected 0 wait left, got %v", m2.WaitLeft(limit))
	}
	if !m2.Over(limit) {
		t.Fatal("expected Over when wait backstop exhausted")
	}
}

func TestMeterClockFailureAndDefaultClock(t *testing.T) {
	// Ensure failed thread clock readings degrade gracefully without panicking.
	_, _, cpuOK := withMockClocks(t, time.Unix(3000, 0), 0)
	*cpuOK = false
	m := NewMeter()
	m.Enter()
	if m.IsActive() {
		t.Fatal("meter should stay inactive when ThreadClockNow fails")
	}
	m.Leave(false)

	// Exercise the real threadclock.CurrentNow implementation directly.
	if d, ok := threadclock.CurrentNow(); !ok || d < 0 {
		t.Fatalf("threadclock.CurrentNow returned (%v, %v)", d, ok)
	}
}

func TestMeterLargeLimitSaturation(t *testing.T) {
	// Verify large limits saturate cleanly instead of overflowing int64.
	_, _, _ = withMockClocks(t, time.Unix(4000, 0), 0)
	m := NewMeter()
	m.Enter()
	huge := time.Duration(math.MaxInt64 / 2)
	if left := m.WaitLeft(huge); left != math.MaxInt64 {
		t.Fatalf("expected saturated WaitLeft=%v, got %v", time.Duration(math.MaxInt64), left)
	}
	if m.Over(huge) {
		t.Fatal("expected Over(huge) to be false for fresh meter")
	}
}
