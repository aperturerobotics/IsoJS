package vm

import (
	"runtime"
	"time"

	"github.com/aperturerobotics/isojs/threadclock"
)

// cpuClock counts the thread CPU time of a run for Limits.Clock
// ClockThreadCPU, psychoscript's Clock::ThreadCpu: a loaded machine, which
// keeps the thread waiting for a core, never times the run out.
//
// It counts only stretches run inside Pinned, where the goroutine stays on one
// OS thread so the thread's CPU clock measures the run alone. used holds the
// finished stretches; while on, base is the thread's CPU time when the current
// stretch began.
type cpuClock struct {
	used time.Duration
	base time.Duration
	on   bool
}

// Pinned runs f with the calling goroutine locked to its OS thread. Under
// Limits.Clock ClockThreadCPU the timeout counts that thread's CPU time while
// f runs. Outside Pinned, under ClockWall, or on a platform without a thread
// CPU clock, the timeout counts wall time since the run started.
func (v *Vm) Pinned(f func()) {
	// A wall-clock run, or a stretch already pinned, needs no clock of its own.
	if v.Limits.Clock != ClockThreadCPU || v.cpu.on {
		f()
		return
	}

	// Pin the goroutine, then count the thread's CPU time across f.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	base, ok := threadclock.CurrentNow()
	if !ok {
		f()
		return
	}
	v.cpu.on, v.cpu.base = true, base
	defer func() {
		now, _ := threadclock.CurrentNow()
		v.cpu.used += now - v.cpu.base
		v.cpu.on = false
	}()
	f()
}

// elapsed is the time the timeout counts: the run's thread CPU time inside
// Pinned under ClockThreadCPU, otherwise wall time since the run started.
func (v *Vm) elapsed() time.Duration {
	if v.cpu.on {
		if now, ok := threadclock.CurrentNow(); ok {
			return v.cpu.used + now - v.cpu.base
		}
	}
	return time.Since(v.Start)
}
