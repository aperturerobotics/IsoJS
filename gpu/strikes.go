package gpu

import (
	"time"
)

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
