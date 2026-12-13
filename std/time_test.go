package std

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/core"
)

// callNs invokes the named function member of ns and awaits its result.
func callNs(t *testing.T, ns core.HostValue, name string, args ...core.HostValue) (core.HostValue, error) {
	t.Helper()
	fn, ok := ns.Field(name)
	if !ok || fn.Kind != core.KindFunction {
		t.Fatalf("missing function member %q", name)
	}
	return fn.Call(args, &core.CallContext{})
}

// thrownKind returns the ErrKind and message of a thrown host error, failing if err is not one.
func thrownKind(t *testing.T, err error) (string, string) {
	t.Helper()
	var thrown *core.ThrownError
	if !errors.As(err, &thrown) {
		t.Fatalf("expected *core.ThrownError, got %T: %v", err, err)
	}
	return thrown.Value.ErrKind, thrown.Value.ErrMsg
}

func TestSystemClock(t *testing.T) {
	c := SystemClock()
	before := uint64(time.Now().UnixMilli())
	got := c.Now()
	after := uint64(time.Now().UnixMilli())
	if got < before || got > after {
		t.Fatalf("SystemClock().Now() = %d, want within [%d, %d]", got, before, after)
	}
	ms, err := c.NowMs()
	if err != nil || ms < float64(before) {
		t.Fatalf("NowMs() = %v, %v", ms, err)
	}
}

func TestSystemClockWith(t *testing.T) {
	calls := 0
	c := SystemClockWith(func() uint64 {
		calls++
		return 1_700_000_000_123
	})
	if got := c.Now(); got != 1_700_000_000_123 {
		t.Fatalf("Now() = %d", got)
	}
	if ms, err := c.NowMs(); err != nil || ms != 1_700_000_000_123 {
		t.Fatalf("NowMs() = %v, %v", ms, err)
	}
	if calls != 2 {
		t.Fatalf("provider called %d times, want 2", calls)
	}

	// A nil provider and the zero Clock both read as zero rather than panicking.
	if got := SystemClockWith(nil).Now(); got != 0 {
		t.Fatalf("nil provider Now() = %d, want 0", got)
	}
	if got := (Clock{}).Now(); got != 0 {
		t.Fatalf("zero Clock Now() = %d, want 0", got)
	}
}

func TestManualClock(t *testing.T) {
	c := ManualClock(42)
	if got := c.Now(); got != 42 {
		t.Fatalf("Now() = %d, want 42", got)
	}
	if ms, err := c.NowMs(); err != nil || ms != 42 {
		t.Fatalf("NowMs() = %v, %v", ms, err)
	}

	// Copies of a manual clock share the same underlying cell.
	copied := c
	copied.manual.Add(8)
	if got := c.Now(); got != 50 {
		t.Fatalf("shared Now() = %d, want 50", got)
	}
}

func TestUTCOffsetMs(t *testing.T) {
	off, name := ManualClock(0).UTCOffsetMs(1_700_000_000_000)
	if off != 0 || name != "UTC" {
		t.Fatalf("manual offset = %v %q, want 0 UTC", off, name)
	}

	const at = 1_700_000_000_000
	wantOff, wantName := core.SystemUTCOffsetMs(at)
	gotOff, gotName := SystemClock().UTCOffsetMs(at)
	if gotOff != wantOff || gotName != wantName {
		t.Fatalf("system offset = %v %q, want %v %q", gotOff, gotName, wantOff, wantName)
	}
	gotOff, gotName = SystemClockWith(func() uint64 { return 0 }).UTCOffsetMs(at)
	if gotOff != wantOff || gotName != wantName {
		t.Fatalf("SystemClockWith offset = %v %q, want %v %q", gotOff, gotName, wantOff, wantName)
	}
}

func TestClockImplementsClockProvider(t *testing.T) {
	var _ core.ClockProvider = ManualClock(0)
	var _ core.ClockProvider = SystemClock()
}

func TestTimeNamespaceNow(t *testing.T) {
	ns := TimeNamespace(ManualClock(1234))
	v, err := callNs(t, ns, "now")
	if err != nil || v.Kind != core.KindNumber || v.Number != 1234 {
		t.Fatalf("now() = %+v, %v", v, err)
	}

	sys := TimeNamespace(SystemClockWith(func() uint64 { return 99 }))
	v, err = callNs(t, sys, "now")
	if err != nil || v.Number != 99 {
		t.Fatalf("system now() = %+v, %v", v, err)
	}
}

func TestTimeNamespaceManualSleep(t *testing.T) {
	clock := ManualClock(1000)
	ns := TimeNamespace(clock)

	cases := []struct {
		name string
		args []core.HostValue
		want uint64
	}{
		{"positive", []core.HostValue{core.NumberValue(250)}, 1250},
		{"fractional truncates", []core.HostValue{core.NumberValue(10.9)}, 1260},
		{"zero", []core.HostValue{core.NumberValue(0)}, 1260},
		{"negative", []core.HostValue{core.NumberValue(-500)}, 1260},
		{"negative infinity", []core.HostValue{core.NumberValue(math.Inf(-1))}, 1260},
		{"NaN", []core.HostValue{core.NumberValue(math.NaN())}, 1260},
		{"missing", nil, 1260},
		{"non-number", []core.HostValue{core.StringValue("100")}, 1260},
	}
	for _, tc := range cases {
		v, err := callNs(t, ns, "sleep", tc.args...)
		if err != nil || v.Kind != core.KindUndefined {
			t.Fatalf("%s: sleep() = %+v, %v", tc.name, v, err)
		}
		if got := clock.Now(); got != tc.want {
			t.Fatalf("%s: clock = %d, want %d", tc.name, got, tc.want)
		}
	}

	// The namespace's now() observes the advanced clock.
	if v, _ := callNs(t, ns, "now"); v.Number != 1260 {
		t.Fatalf("now() after sleeps = %v, want 1260", v.Number)
	}
}

func TestTimeNamespaceManualSleepSaturates(t *testing.T) {
	for _, ms := range []float64{math.Inf(1), 1e300, float64(math.MaxUint64)} {
		clock := ManualClock(5)
		if _, err := callNs(t, TimeNamespace(clock), "sleep", core.NumberValue(ms)); err != nil {
			t.Fatalf("sleep(%v): %v", ms, err)
		}
		if got := clock.Now(); got != math.MaxUint64 {
			t.Fatalf("sleep(%v): clock = %d, want MaxUint64", ms, got)
		}
		// Further sleeps stay saturated rather than wrapping around.
		if _, err := callNs(t, TimeNamespace(clock), "sleep", core.NumberValue(10)); err != nil {
			t.Fatal(err)
		}
		if got := clock.Now(); got != math.MaxUint64 {
			t.Fatalf("clock wrapped to %d", got)
		}
	}
}

func TestTimeNamespaceManualSleepIsImmediate(t *testing.T) {
	fn, _ := TimeNamespace(ManualClock(0)).Field("sleep")
	ret := fn.Func.Call(core.NumberValue(1e9))
	select {
	case res, ok := <-ret.Pending:
		if !ok || res.Err != nil {
			t.Fatalf("unexpected result %+v ok=%v", res, ok)
		}
	default:
		t.Fatal("manual sleep should settle without blocking")
	}
}

func TestTimeNamespaceSystemSleep(t *testing.T) {
	ns := TimeNamespace(SystemClock())

	start := time.Now()
	if _, err := callNs(t, ns, "sleep", core.NumberValue(15)); err != nil {
		t.Fatalf("sleep(15): %v", err)
	}
	if elapsed := time.Since(start); elapsed < 15*time.Millisecond {
		t.Fatalf("sleep(15) returned after %v", elapsed)
	}

	// Zero, negative, and NaN durations complete promptly.
	for _, ms := range []float64{0, -1000, math.NaN(), math.Inf(-1)} {
		start := time.Now()
		if _, err := callNs(t, ns, "sleep", core.NumberValue(ms)); err != nil {
			t.Fatalf("sleep(%v): %v", ms, err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("sleep(%v) took %v", ms, elapsed)
		}
	}
}

func TestSleepHelpers(t *testing.T) {
	waits := []struct {
		in   float64
		want time.Duration
	}{
		{math.NaN(), 0},
		{-1, 0},
		{0, 0},
		{1, time.Millisecond},
		{1.9, time.Millisecond},
		{1500, 1500 * time.Millisecond},
		{float64(maxSleep/time.Millisecond) - 1, maxSleep - time.Millisecond},
		{float64(maxSleep / time.Millisecond), maxSleep},
		{1e12, maxSleep},
		{1e300, maxSleep},
		{math.Inf(1), maxSleep},
	}
	for _, tc := range waits {
		if got := systemSleepWait(tc.in); got != tc.want {
			t.Fatalf("systemSleepWait(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}

	manual := []struct {
		in   float64
		want uint64
	}{
		{math.NaN(), 0},
		{-5, 0},
		{0, 0},
		{7.5, 7},
		{1 << 53, 1 << 53},
		{float64(math.MaxUint64), math.MaxUint64},
		{math.Inf(1), math.MaxUint64},
	}
	for _, tc := range manual {
		if got := manualSleepMs(tc.in); got != tc.want {
			t.Fatalf("manualSleepMs(%v) = %d, want %d", tc.in, got, tc.want)
		}
	}

	if got := sleepMillis(nil); got != 0 {
		t.Fatalf("sleepMillis(nil) = %v", got)
	}
	inf := core.NumberValue(math.Inf(1))
	if got := sleepMillis(&inf); !math.IsInf(got, 1) {
		t.Fatalf("sleepMillis(+Inf) = %v, want +Inf preserved", got)
	}
}
