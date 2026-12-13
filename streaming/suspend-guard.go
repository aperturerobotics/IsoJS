package streaming

import (
	"sync/atomic"
)

// SuspendGuard blocks VM suspension while a streaming body can still deliver data.
type SuspendGuard struct {
	// Label is the diagnostic label of the guard.
	Label    string
	released atomic.Bool
}

// NewSuspendGuard creates an active SuspendGuard with the given diagnostic label.
func NewSuspendGuard(label string) *SuspendGuard {
	return &SuspendGuard{Label: label}
}

// Release marks the guard released so suspension is no longer blocked.
func (g *SuspendGuard) Release() {
	if g != nil {
		g.released.Store(true)
	}
}

// Released reports whether the guard has been released.
func (g *SuspendGuard) Released() bool {
	if g == nil {
		return true
	}
	return g.released.Load()
}
