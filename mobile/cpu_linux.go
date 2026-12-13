//go:build linux || android

package mobile

import (
	"syscall"
	"time"
	"unsafe"
)

const (
	linuxClockThreadCPUTimeID = 3
	linuxCPUClockPerThread    = 4
	linuxCPUClockSched        = 2
)

type threadClockHandle int32

func currentThreadClockHandle() threadClockHandle {
	// Encode the calling thread's kernel TID as a per-thread sched CPU clock ID,
	// matching pthread_getcpuclockid(pthread_self(), &id).
	tid := int32(syscall.Gettid())
	if tid <= 0 {
		return threadClockHandle(linuxClockThreadCPUTimeID)
	}
	id := (^tid << 3) | linuxCPUClockPerThread | linuxCPUClockSched
	return threadClockHandle(id)
}

func readThreadClockHandle(h threadClockHandle) time.Duration {
	// Read thread CPU time directly via clock_gettime.
	var ts syscall.Timespec
	_, _, errno := syscall.Syscall(
		syscall.SYS_CLOCK_GETTIME,
		uintptr(h),
		uintptr(unsafe.Pointer(&ts)),
		0,
	)
	if errno != 0 || ts.Sec < 0 || ts.Nsec < 0 {
		return 0
	}
	return time.Duration(ts.Sec)*time.Second + time.Duration(ts.Nsec)*time.Nanosecond
}
