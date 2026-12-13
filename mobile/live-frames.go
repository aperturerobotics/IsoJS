package mobile

import (
	"sync"
)

// LiveFrames holds a direct reference to a LiveRun for low-overhead frame delivery.
type LiveFrames struct {
	mu  sync.Mutex
	run *LiveRun
}

// Send delivers a Frame directly to the underlying run without JSON encoding.
// Returns 0 on success, or 1 if the run has ended or been closed.
func (lf *LiveFrames) Send(f Frame) int32 {
	// Snapshot the run reference under lock.
	lf.mu.Lock()
	run := lf.run
	lf.mu.Unlock()
	if run == nil {
		return 1
	}

	// Enqueue the structured frame message on the run.
	if err := run.DeliverValue(FrameMessage(f)); err != nil {
		return 1
	}
	return 0
}

// Close releases the reference to the underlying LiveRun.
func (lf *LiveFrames) Close() {
	lf.mu.Lock()
	lf.run = nil
	lf.mu.Unlock()
}
