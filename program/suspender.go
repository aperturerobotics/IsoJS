package program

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
