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

	// waited is the wall-clock time the run spent waiting on host calls,
	// which waitBackstop bounds.
	waited time.Duration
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

// waitBackstop is how many times Limits.TimeoutMS a run under ClockThreadCPU
// may spend waiting on host calls, on the wall clock: psychoscript's
// WAIT_BACKSTOP (cpu.rs). A wait takes no CPU time, so without it a call the
// host never settles would hold the run forever.
const waitBackstop = 10

// WaitDeadline is the wall-clock instant a wait on host calls must end by
// under Limits.TimeoutMS, as psychoscript's block and arm_timeout compute it:
// under ClockThreadCPU the run's waits so far count against waitBackstop
// times the timeout; otherwise the timeout counts from the run's start. ok is
// false when the run has no timeout. A driver records each wait with
// Waited, which fails the run once it reaches the deadline.
func (v *Vm) WaitDeadline() (at time.Time, ok bool) {
	// A run without a timeout waits as long as its host calls take.
	ms := v.Limits.TimeoutMS
	if ms == nil {
		return time.Time{}, false
	}

	// Under ClockThreadCPU the waits have their own budget on the wall clock.
	limit := time.Duration(*ms) * time.Millisecond
	if v.Limits.Clock == ClockThreadCPU {
		return time.Now().Add(max(waitBackstop*limit-v.cpu.waited, 0)), true
	}
	return v.Start.Add(limit), true
}

// Waited records a wait on host calls that began at since and ended now,
// then checks the run's time, failing it with TimeoutExceeded once its waits
// pass the backstop (or, on the wall clock, its timeout).
func (v *Vm) Waited(since time.Time) Res {
	if v.Limits.Clock == ClockThreadCPU {
		v.cpu.waited += time.Since(since)
	}
	return v.CheckTime()
}

// waitOver reports whether a ClockThreadCPU run's waits on host calls reached
// waitBackstop times its timeout of ms milliseconds.
func (v *Vm) waitOver(ms uint64) bool {
	return v.Limits.Clock == ClockThreadCPU && v.cpu.waited >= waitBackstop*time.Duration(ms)*time.Millisecond
}
