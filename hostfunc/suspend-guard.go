package hostfunc

import (
	"sync/atomic"
)

// SuspendGuard prevents a run from suspending while active and attached to a reachable HostFunction.
type SuspendGuard struct {
	active            atomic.Bool
	reason            string
	streamingResponse bool
}

// NewSuspendGuard creates an active SuspendGuard with the given refusal reason.
func NewSuspendGuard(reason string) *SuspendGuard {
	g := &SuspendGuard{reason: reason}
	g.active.Store(true)
	return g
}

// Release marks the guarded resource as closed so suspension may proceed.
func (g *SuspendGuard) Release() {
	g.active.Store(false)
}

// IsActive reports whether this guard still blocks suspension.
func (g *SuspendGuard) IsActive() bool {
	return g.active.Load()
}

// Reason returns the reason associated with this guard.
func (g *SuspendGuard) Reason() string {
	return g.reason
}
