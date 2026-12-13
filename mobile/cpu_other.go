//go:build !(darwin && cgo) && !linux && !android

package mobile

import (
	"sync"
	"time"
)

type threadClockHandle struct{}

var (
	fallbackClockOriginOnce sync.Once
	fallbackClockOrigin     time.Time
)

func currentThreadClockHandle() threadClockHandle {
	return threadClockHandle{}
}

func readThreadClockHandle(_ threadClockHandle) time.Duration {
	fallbackClockOriginOnce.Do(func() {
		fallbackClockOrigin = time.Now()
	})
	return time.Since(fallbackClockOrigin)
}
