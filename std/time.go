package std

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/aperturerobotics/isojs/core"
)

// maxSleep caps any single sleep call to one hour.
const maxSleep = time.Hour

// ClockKind distinguishes a system wall clock from a deterministic manual clock.
type ClockKind uint8

const (
	// ClockSystem reads the wall clock and sleeps in real time.
	ClockSystem ClockKind = iota
	// ClockManual keeps a deterministic time that sleeping advances.
	ClockManual
)

// Clock supplies Unix millisecond timestamps and controls how sleep advances time.
type Clock struct {
	kind   ClockKind
	system func() uint64
	manual *atomic.Uint64
}

// SystemClock returns a Clock backed by the machine's system time.
func SystemClock() Clock {
	return Clock{
		kind: ClockSystem,
		system: func() uint64 {
			now := time.Now().UnixMilli()
			if now < 0 {
				return 0
			}
			return uint64(now)
		},
	}
}

// SystemClockWith returns a system Clock backed by a custom millisecond provider.
func SystemClockWith(read func() uint64) Clock {
	return Clock{
		kind:   ClockSystem,
		system: read,
	}
}

// ManualClock returns a deterministic clock starting at nowMs Unix milliseconds.
// Sleeping on a manual clock advances it immediately without blocking.
func ManualClock(nowMs uint64) Clock {
	var cell atomic.Uint64
	cell.Store(nowMs)
	return Clock{
		kind:   ClockManual,
		manual: &cell,
	}
}

// Now returns the current time in Unix milliseconds.
func (c Clock) Now() uint64 {
	if c.kind == ClockManual && c.manual != nil {
		return c.manual.Load()
	}
	if c.system != nil {
		return c.system()
	}
	return 0
}

// NowMs implements core.ClockProvider.
func (c Clock) NowMs() (float64, error) {
	return float64(c.Now()), nil
}

// UTCOffsetMs implements core.ClockProvider. Manual clocks always report UTC.
func (c Clock) UTCOffsetMs(utcMs float64) (float64, string) {
	if c.kind == ClockManual {
		return 0, "UTC"
	}
	return core.SystemUTCOffsetMs(utcMs)
}

// sleepMillis reads a sleep duration in milliseconds, mapping NaN, negatives, and
// non-numbers to zero while preserving +Inf and huge values for later saturation.
func sleepMillis(v *core.HostValue) float64 {
	if v == nil || v.Kind != core.KindNumber || math.IsNaN(v.Number) || v.Number < 0 {
		return 0
	}
	return v.Number
}

// systemSleepWait converts millis to a real sleep duration capped at maxSleep without
// overflowing int64 or time.Duration.
func systemSleepWait(millis float64) time.Duration {
	if math.IsNaN(millis) || millis <= 0 {
		return 0
	}
	if millis >= float64(maxSleep/time.Millisecond) {
		return maxSleep
	}
	return time.Duration(uint64(millis)) * time.Millisecond
}

// manualSleepMs converts millis to a manual clock advance, saturating at math.MaxUint64.
func manualSleepMs(millis float64) uint64 {
	if math.IsNaN(millis) || millis <= 0 {
		return 0
	}
	// float64(math.MaxUint64) rounds up to 2^64, so >= catches +Inf and every overflow.
	if millis >= float64(math.MaxUint64) {
		return math.MaxUint64
	}
	return uint64(millis)
}

// advanceManual adds ms to cell, saturating at math.MaxUint64 instead of wrapping.
func advanceManual(cell *atomic.Uint64, ms uint64) {
	for {
		cur := cell.Load()
		next := cur + ms
		if next < cur {
			next = math.MaxUint64
		}
		if cell.CompareAndSwap(cur, next) {
			return
		}
	}
}

// TimeNamespace constructs the host "time" namespace with now() and sleep(ms).
func TimeNamespace(clock Clock) core.HostValue {
	nowFn := core.NewSyncHostFunction(func(_ []core.HostValue) (core.HostValue, error) {
		return core.NumberValue(float64(clock.Now())), nil
	})

	sleepFn := core.NewAsyncHostFunction(func(args []core.HostValue) core.Returned {
		// Treat NaN, negative, and non-numeric durations as zero; keep +Inf so it saturates below.
		millis := sleepMillis(argAt(args, 0))
		ch := make(chan core.AsyncResult, 1)
		if clock.kind == ClockManual && clock.manual != nil {
			advanceManual(clock.manual, manualSleepMs(millis))
			ch <- core.AsyncResult{Value: core.Undefined()}
			close(ch)
			return core.Pending(ch)
		}
		wait := systemSleepWait(millis)
		go func() {
			time.Sleep(wait) //gostyle:timer deadline
			ch <- core.AsyncResult{Value: core.Undefined()}
			close(ch)
		}()
		return core.Pending(ch)
	})

	return objectOf(
		fieldPair("now", core.FuncValue(nowFn)),
		fieldPair("sleep", core.FuncValue(sleepFn)),
	)
}
