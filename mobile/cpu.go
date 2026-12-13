// Package mobile provides thread CPU time measurement and frame performance hint tracking
// for mobile live runs.
package mobile

import "time"

// ThreadClock measures CPU time used by the captured OS thread.
type ThreadClock struct {
	handle threadClockHandle
	start  time.Duration
}

// CurrentThreadClock captures the CPU clock for the calling thread.
func CurrentThreadClock() ThreadClock {
	h := currentThreadClockHandle()
	return ThreadClock{handle: h, start: readThreadClockHandle(h)}
}

// Now returns the cumulative CPU time used by the captured thread.
func (c ThreadClock) Now() time.Duration {
	return readThreadClockHandle(c.handle)
}

// Elapsed returns the CPU time elapsed on the captured thread since it was captured.
func (c ThreadClock) Elapsed() time.Duration {
	now := readThreadClockHandle(c.handle)
	if now < c.start {
		return 0
	}
	return now - c.start
}
