//go:build !(darwin && cgo) && !linux

package threadclock

import (
	"sync"
	"time"
)

const measuresCPU = false

// Handle is a fallback token on platforms without thread CPU clocks.
type Handle struct {
	closed bool
}

var (
	originOnce sync.Once
	originTime time.Time
)

func getOrigin() time.Time {
	originOnce.Do(func() {
		originTime = time.Now()
	})
	return originTime
}

func currentHandle() Handle       { return Handle{} }
func cloneHandle(h Handle) Handle { return h }
func closeHandle(h *Handle) {
	h.closed = true
}

func readHandle(h Handle) time.Duration {
	if h.closed {
		return 0
	}
	return time.Since(getOrigin())
}

func currentNow() (time.Duration, bool) {
	return time.Since(getOrigin()), true
}
