package program

import (
	"sync"
	"sync/atomic"
)

// Shared holds the synchronization state shared between a running Program and
// all of its Suspender handles: pending suspend requests, active synchronous
// host calls, wakeup callbacks, and the final RunOutcome.
type Shared struct {
	requested atomic.Bool
	// watched tracks whether any Suspender has been created, so synchronous
	// host calls only acquire the lock when suspension is possible.
	watched atomic.Bool

	mu              sync.Mutex
	cond            *sync.Cond
	hasRequest      bool
	requestMaxBytes *int
	hasReply        bool
	replyOutcome    RunOutcome
	replyErr        error
	syncCall        *RunningCall
	syncCallBuf     RunningCall
	wakeFn          func()
	finished        *RunOutcome
}

// NewShared constructs an initialized Shared coordinator.
func NewShared() *Shared {
	s := &Shared{}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func (s *Shared) ensureCondLocked() {
	if s.cond == nil {
		s.cond = sync.NewCond(&s.mu)
	}
}

// Requested reports whether a suspend request is currently pending.
func (s *Shared) Requested() bool {
	return s.requested.Load()
}

// Watched reports whether at least one Suspender is observing this run.
func (s *Shared) Watched() bool {
	return s.watched.Load()
}

// EnterSync records an active synchronous host call that blocks suspension and
// wakes any waiting Suspender so it can fail promptly.
func (s *Shared) EnterSync(key, path string) {
	// Store the active synchronous call and notify waiting suspenders immediately.
	s.mu.Lock()
	s.ensureCondLocked()
	s.syncCallBuf = RunningCall{Key: key, Path: path}
	s.syncCall = &s.syncCallBuf
	s.cond.Broadcast()
	s.mu.Unlock()
}

// LeaveSync clears the active synchronous host call when watched.
func (s *Shared) LeaveSync() {
	// Clear the active synchronous call only when a Suspender is watching.
	if !s.watched.Load() {
		return
	}
	s.mu.Lock()
	s.syncCall = nil
	s.mu.Unlock()
}

func (s *Shared) setWaker(wake func()) {
	// Record the wake callback only when suspension is actively watched.
	if !s.watched.Load() {
		return
	}
	s.mu.Lock()
	s.wakeFn = wake
	s.mu.Unlock()
}

func (s *Shared) takeRequest() (hasRequest bool, maxBytes *int) {
	if !s.requested.Load() {
		return false, nil
	}
	// Atomically claim any pending suspend request and clear the fast-path flag.
	s.mu.Lock()
	if !s.hasRequest {
		s.mu.Unlock()
		return false, nil
	}
	maxBytes = s.requestMaxBytes
	s.hasRequest = false
	s.requestMaxBytes = nil
	s.requested.Store(false)
	s.mu.Unlock()
	return true, maxBytes
}

func (s *Shared) answer(outcome RunOutcome, err error) {
	// Deliver the checkpoint result to any goroutine waiting in Suspender.Suspend.
	s.mu.Lock()
	s.ensureCondLocked()
	s.hasReply = true
	s.replyOutcome = outcome
	s.replyErr = err
	s.cond.Broadcast()
	s.mu.Unlock()
}

func (s *Shared) finish(outcome RunOutcome) {
	// Record the terminal outcome and resolve any still-pending suspend request.
	s.mu.Lock()
	s.ensureCondLocked()
	copied := outcome
	s.finished = &copied
	if s.hasRequest {
		s.hasRequest = false
		s.requestMaxBytes = nil
		s.hasReply = true
		s.replyOutcome = copied
		s.replyErr = nil
	}
	s.requested.Store(false)
	s.cond.Broadcast()
	s.mu.Unlock()
}

func (s *Shared) takeReplyOrSyncLocked() (RunOutcome, error, bool) {
	// Check reply, terminal completion, or newly entered synchronous host call.
	if s.hasReply {
		outcome, err := s.replyOutcome, s.replyErr
		s.hasReply = false
		s.replyOutcome = RunOutcome{}
		s.replyErr = nil
		return outcome, err, true
	}
	if s.finished != nil {
		return *s.finished, nil, true
	}
	if s.syncCall != nil {
		call := *s.syncCall
		s.hasRequest = false
		s.requestMaxBytes = nil
		s.requested.Store(false)
		return RunOutcome{}, newRunningSuspendError([]RunningCall{call}), true
	}
	return RunOutcome{}, nil, false
}
