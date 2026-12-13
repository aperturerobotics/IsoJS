//go:build linux

package threadclock

import (
	"syscall"
	"time"
	"unsafe"
)

const (
	measuresCPU = true

	// Linux POSIX clock constants for thread CPU time.
	clockThreadCPUTimeID = 3
	cpuClockPerThread    = 4
	cpuClockSched        = 2
)

// Handle wraps a Linux thread CPU clockid_t.
type Handle struct {
	id     int32
	closed bool
}

func currentHandle() Handle {
	// Encode the calling thread's kernel TID as a per-thread sched CPU clock ID,
	// matching pthread_getcpuclockid(pthread_self(), &id).
	tid := int32(syscall.Gettid())
	if tid <= 0 {
		return Handle{id: clockThreadCPUTimeID}
	}
	id := (^tid << 3) | cpuClockPerThread | cpuClockSched
	return Handle{id: id}
}

func cloneHandle(h Handle) Handle {
	return h
}

func closeHandle(h *Handle) {
	h.closed = true
}

func readClock(id int32) (time.Duration, bool) {
	// Read thread CPU time directly via clock_gettime.
	var ts syscall.Timespec
	_, _, errno := syscall.Syscall(
		syscall.SYS_CLOCK_GETTIME,
		uintptr(id),
		uintptr(unsafe.Pointer(&ts)),
		0,
	)
	if errno != 0 || ts.Sec < 0 || ts.Nsec < 0 {
		return 0, false
	}
	return time.Duration(ts.Sec)*time.Second + time.Duration(ts.Nsec)*time.Nanosecond, true
}

func readHandle(h Handle) time.Duration {
	if h.closed {
		return 0
	}
	d, ok := readClock(h.id)
	if !ok {
		return 0
	}
	return d
}

func currentNow() (time.Duration, bool) {
	return readClock(clockThreadCPUTimeID)
}
