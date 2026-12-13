// Package threadclock reads per-thread OS CPU time (user + system), used by
// ThreadCpu execution budgets and host schedulers.
package threadclock

import "time"

// ThreadClock reads a thread's CPU time: captured on the target thread via
// Current and readable from any goroutine or OS thread via Now.
type ThreadClock struct {
	handle Handle
}

// Current returns a ThreadClock bound to the calling OS thread. Callers in Go
// should pin the goroutine with runtime.LockOSThread while timing that thread.
func Current() ThreadClock {
	return ThreadClock{handle: currentHandle()}
}

// Now returns the CPU time (user + system) consumed by the thread, or 0 once
// the thread has exited and the OS has released it.
func (c ThreadClock) Now() time.Duration {
	return readHandle(c.handle)
}

// Clone acquires an independent reference to the same thread handle.
func (c ThreadClock) Clone() ThreadClock {
	return ThreadClock{handle: cloneHandle(c.handle)}
}

// Close releases any OS reference held by this ThreadClock.
func (c *ThreadClock) Close() {
	if c == nil {
		return
	}
	closeHandle(&c.handle)
}

// CurrentNow reads the calling OS thread's CPU time directly without
// allocating or duplicating a cross-thread handle.
func CurrentNow() (time.Duration, bool) {
	return currentNow()
}
