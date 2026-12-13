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
	s.syncCall = &RunningCall{Key: key, Path: path}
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
	// Atomically claim any pending suspend request and clear the fast-path flag.
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasRequest {
		return false, nil
	}
	maxBytes = s.requestMaxBytes
	s.hasRequest = false
	s.requestMaxBytes = nil
	s.requested.Store(false)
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

// Suspender suspends a running Program from another goroutine.
type Suspender struct {
	shared *Shared
}

// Suspend saves the run's state and stops it at its next safe point, returning
// the same RunOutcome as the run itself. If the run has already ended, Suspend
// returns its finished outcome. If an un-suspendable host call is in progress
// or the serialized state exceeds maxBytes, Suspend returns a *SuspendError
// while leaving the run running.
func (s Suspender) Suspend(maxBytes *int) (RunOutcome, error) {
	// Acquire the shared lock and ensure the condition variable is initialized.
	shared := s.shared
	shared.mu.Lock()
	defer shared.mu.Unlock()
	shared.ensureCondLocked()

	// Fast-path return when the run already finished or is inside a sync call.
	if shared.finished != nil {
		return *shared.finished, nil
	}
	if shared.syncCall != nil {
		return RunOutcome{}, newRunningSuspendError([]RunningCall{*shared.syncCall})
	}

	// Register the suspend request and clear any stale reply state.
	shared.hasRequest = true
	shared.requestMaxBytes = maxBytes
	shared.hasReply = false
	shared.replyOutcome = RunOutcome{}
	shared.replyErr = nil
	shared.requested.Store(true)

	// Wake the driving goroutine outside the lock if it is currently parked.
	wake := shared.wakeFn
	shared.wakeFn = nil
	if wake != nil {
		shared.mu.Unlock()
		wake()
		shared.mu.Lock()
	}

	// Wait until the program answers, finishes, or enters a synchronous host call.
	for {
		if outcome, err, ok := shared.takeReplyOrSyncLocked(); ok {
			return outcome, err
		}
		shared.cond.Wait()
	}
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
