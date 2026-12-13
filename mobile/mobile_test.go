package mobile

import (
	"math"
	"testing"
)

type spyReporter struct {
	targets []int64
	actuals []int64
}

func (s *spyReporter) UpdateTarget(nanos int64) { s.targets = append(s.targets, nanos) }
func (s *spyReporter) ReportActual(nanos int64) { s.actuals = append(s.actuals, nanos) }

func TestThreadClock(t *testing.T) {
	// Verify ThreadClock returns non-negative monotonic CPU time.
	clk := CurrentThreadClock()
	var acc int
	for i := range 10000 {
		acc += i
	}
	_ = acc
	if clk.Now() < 0 || clk.Elapsed() < 0 {
		t.Fatalf("expected non-negative CPU duration")
	}
}

func TestHintSession(t *testing.T) {
	// Verify target tightening and work duration reporting.
	rep := &spyReporter{}
	sess := NewHintSession(rep)
	if sess.Target() != defaultTargetNanos {
		t.Fatalf("expected default target %d, got %d", defaultTargetNanos, sess.Target())
	}

	// Sub-4ms and NaN deltas are ignored.
	tooSmall := 0.002
	nan := math.NaN()
	sess.Frame(&tooSmall)
	sess.Frame(&nan)
	if len(rep.targets) != 0 {
		t.Fatalf("expected no target updates for invalid deltas, got %v", rep.targets)
	}

	// A 120Hz delta (8.33ms) tightens the target.
	fast := 0.008333333
	sess.Frame(&fast)
	if len(rep.targets) != 1 || rep.targets[0] != int64(fast*1e9) {
		t.Fatalf("expected one target update, got %v", rep.targets)
	}

	// Idle reports at least 1ns of actual work and clears active frame.
	sess.Idle()
	sess.Idle()
	if len(rep.actuals) != 1 || rep.actuals[0] < 1 {
		t.Fatalf("expected one positive work report, got %v", rep.actuals)
	}
}
