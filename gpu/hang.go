package gpu

import (
	"sync/atomic"
	"time"
)

const (
	// Hang is the threshold after which unfinished GPU work is considered hung.
	Hang = 250 * time.Millisecond
	// StrikeWindow is the window within which two device-loss strikes stop all canvases.
	StrikeWindow = 60 * time.Second
	// HangMessage is the client error reported when GPU work hangs or strikes out.
	HangMessage = "GPU work hung"
)

// Submit tracks a single submitted batch's completion and hang status.
type Submit struct {
	submittedAt time.Time
	done        atomic.Bool
	hung        atomic.Bool
	forgotten   atomic.Bool
}

func newSubmit(q Queue) *Submit {
	// Record submit timestamp and register completion callback on the queue.
	s := &Submit{submittedAt: time.Now()}
	if q != nil {
		q.OnSubmittedWorkDone(func() {
			if !s.forgotten.Load() {
				s.done.Store(true)
			}
		})
	}
	return s
}

func (s *Submit) isDone() bool {
	return s.done.Load()
}

func (s *Submit) isHung() bool {
	return s.hung.Load()
}

func (s *Submit) forget() {
	s.forgotten.Store(true)
}

func (s *Submit) judge(now time.Time, after time.Duration) {
	if !s.done.Load() && now.Sub(s.submittedAt) >= after {
		s.hung.Store(true)
	}
}

// Strikes tracks device losses while work is in flight across resets.
type Strikes struct {
	sawFinished bool
	lastStrike  time.Time
	hasStrike   bool
}

func (s *Strikes) finished() {
	s.sawFinished = true
}

// strike records a device loss while work is in flight and reports whether a second
// strike occurred within StrikeWindow.
func (s *Strikes) strike(now time.Time) bool {
	// Require finished work between strikes so consecutive losses count as one reset.
	if !s.sawFinished && s.hasStrike {
		return false
	}
	s.sawFinished = false
	if s.hasStrike && now.Sub(s.lastStrike) <= StrikeWindow {
		return true
	}
	s.lastStrike = now
	s.hasStrike = true
	return false
}
