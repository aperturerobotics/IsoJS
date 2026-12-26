package mobile

import (
	"math"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// defaultTargetNanos is the 60 Hz frame budget in nanoseconds.
	defaultTargetNanos int64 = 16_666_667
	// minFrameDeltaSeconds filters out bursty or sub-240Hz frame intervals.
	minFrameDeltaSeconds = 0.004
)

// HintReporter receives target work duration updates and actual frame work durations.
type HintReporter interface {
	// UpdateTarget sets the target work duration of a frame.
	UpdateTarget(nanos int64)
	// ReportActual reports the work duration of a frame.
	ReportActual(nanos int64)
}

// HintSession tracks frame target duration and active work duration for a single run.
type HintSession struct {
	mu       sync.Mutex
	reporter HintReporter
	target   atomic.Int64
	active   bool
	since    time.Time
}

// NewHintSession creates a HintSession backed by reporter (which may be nil for a no-op session).
func NewHintSession(reporter HintReporter) *HintSession {
	h := &HintSession{
		reporter: reporter,
	}
	h.target.Store(defaultTargetNanos)
	return h
}

// Frame records the start of a frame with optional inter-frame delta dtSeconds.
func (h *HintSession) Frame(dtSeconds *float64) {
	// Convert valid frame deltas to nanoseconds and tighten target if faster.
	var dtNanos int64
	hasDT := false
	if dtSeconds != nil && !math.IsNaN(*dtSeconds) && !math.IsInf(*dtSeconds, 0) && *dtSeconds > minFrameDeltaSeconds {
		dtNanos = int64(*dtSeconds * 1e9)
		hasDT = true
	}

	// Tighten the target when frames come faster, then mark the frame active.
	h.mu.Lock()
	if hasDT && dtNanos < h.target.Load() {
		h.target.Store(dtNanos)
		if h.reporter != nil {
			h.reporter.UpdateTarget(dtNanos)
		}
	}
	h.since = time.Now()
	h.active = true
	h.mu.Unlock()
}

// Idle reports the elapsed work duration of the active frame, if any.
func (h *HintSession) Idle() {
	// Report elapsed frame work in nanoseconds (clamped to at least 1 ns).
	h.mu.Lock()
	if !h.active {
		h.mu.Unlock()
		return
	}
	elapsed := time.Since(h.since).Nanoseconds()
	if elapsed < 1 {
		elapsed = 1
	}
	h.active = false
	reporter := h.reporter
	h.mu.Unlock()

	// Report the elapsed work outside the lock.
	if reporter != nil {
		reporter.ReportActual(elapsed)
	}
}

// Target returns the current target work duration in nanoseconds.
func (h *HintSession) Target() int64 {
	return h.target.Load()
}
