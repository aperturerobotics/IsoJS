package core

import (
	"sync/atomic"
)

// SuspendGuard prevents VM suspension while a host resource (such as an open stream
// or in-flight HTTP request) remains active.
type SuspendGuard struct {
	reason   string
	released atomic.Bool
}

// NewSuspendGuard creates an active suspend guard with the given reason.
func NewSuspendGuard(reason string) *SuspendGuard {
	return &SuspendGuard{reason: reason}
}

// Reason returns the human-readable description of why suspension is blocked.
func (g *SuspendGuard) Reason() string {
	if g == nil {
		return ""
	}
	return g.reason
}

// Release marks the guard as released so suspension is no longer blocked.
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
