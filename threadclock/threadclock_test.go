package threadclock

import (
	"runtime"
	"testing"
	"time"
)

var spinSink uint64

func init() {
	// Keep the main goroutine on the main thread. The runtime parks rather
	// than exits the main thread when a goroutine locked to it returns, so a
	// worker that ran there would keep its clock past the exit the tests
	// wait for.
	runtime.LockOSThread()
}

func spin(d time.Duration) {
	// Burn CPU cycles for the requested wall-clock duration.
	start := time.Now()
	x := spinSink
	for time.Since(start) < d {
		x = x*31 + 7
	}
	spinSink = x
}

func TestCurrentClockTracksCPUWorkAndNotSleep(t *testing.T) {
	// Pin this goroutine to an OS thread so CPU work and sleep occur on the same thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	clock := Current()
	defer clock.Close()

	before := clock.Now()
	wall := time.Now()
	for clock.Now()-before < 30*time.Millisecond && time.Since(wall) < 5*time.Second {
		spin(200 * time.Microsecond)
	}
	spun := clock.Now() - before
	if spun < 30*time.Millisecond {
		t.Fatalf("expected >= 30ms CPU time, got %v", spun)
	}

	// Sleeping should not advance thread CPU time significantly.
	beforeSleep := clock.Now()
	time.Sleep(100 * time.Millisecond)
	slept := clock.Now() - beforeSleep
	if measuresCPU && slept >= 20*time.Millisecond {
		t.Fatalf("sleep advanced CPU time by %v", slept)
	}
}

func TestCurrentNowIsMonotonic(t *testing.T) {
	// Pin to an OS thread and verify CurrentNow advances monotonically under CPU load.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	prev, ok := CurrentNow()
	if !ok {
		t.Fatal("CurrentNow unavailable")
	}
	start := prev
	wall := time.Now()
	for prev-start < 20*time.Millisecond && time.Since(wall) < 5*time.Second {
		spin(200 * time.Microsecond)
		cur, ok := CurrentNow()
		if !ok {
			t.Fatal("CurrentNow failed mid-loop")
		}
		if cur < prev {
			t.Fatalf("clock moved backwards: %v -> %v", prev, cur)
		}
		prev = cur
	}
	if prev-start < 20*time.Millisecond {
		t.Fatalf("expected >= 20ms CPU time, got %v", prev-start)
	}
}

func TestCrossThreadClockReadsAndClone(t *testing.T) {
	// Pin the test goroutine so the worker runs on a separate OS thread that exits when done.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	clockCh := make(chan ThreadClock, 1)
	spunCh := make(chan struct{})
	goCh := make(chan struct{})
	doneCh := make(chan struct{})

	go func() {
		// Pin worker to its own OS thread and leave it locked so the runtime terminates the thread on exit.
		runtime.LockOSThread()
		own := Current()
		clockCh <- own.Clone()
		start := own.Now()
		for own.Now()-start < 40*time.Millisecond {
			spin(200 * time.Microsecond)
		}
		close(spunCh)
		<-goCh
		own.Close()
		close(doneCh)
	}()

	clock := <-clockCh
	copyClock := clock.Clone()
	defer copyClock.Close()
	<-spunCh

	// Reading the worker's clock from another goroutine reflects its CPU time.
	read := clock.Now()
	if read < 30*time.Millisecond {
		t.Fatalf("expected >= 30ms from worker clock, got %v", read)
	}
	close(goCh)
	<-doneCh

	// Once the OS thread exits, its clock settles to zero.
	if measuresCPU {
		deadline := time.Now().Add(5 * time.Second)
		for clock.Now() != 0 && time.Now().Before(deadline) {
			time.Sleep(2 * time.Millisecond)
		}
		if got := clock.Now(); got != 0 {
			t.Fatalf("expected 0 after thread exit, got %v", got)
		}
		if got := copyClock.Now(); got != 0 {
			t.Fatalf("expected 0 on cloned clock after exit, got %v", got)
		}
	}
	clock.Close()
	if got := copyClock.Now(); measuresCPU && got != 0 {
		t.Fatalf("expected 0 on remaining clone, got %v", got)
	}
}

func TestThreadClockCloseSafety(t *testing.T) {
	// Verify nil and repeated Close calls are safe and yield zero thereafter.
	var nilClock *ThreadClock
	nilClock.Close()

	c := Current()
	c.Close()
	c.Close()
	if got := c.Now(); got != 0 {
		t.Fatalf("expected 0 after Close, got %v", got)
	}
}
