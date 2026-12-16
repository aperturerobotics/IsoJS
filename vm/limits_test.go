package vm

import "testing"

// TestDefaultLimits checks that DefaultLimits bounds time and heap and returns fresh pointers.
func TestDefaultLimits(t *testing.T) {
	l := DefaultLimits()
	if l.TimeoutMS == nil || *l.TimeoutMS != DefaultTimeoutMS {
		t.Fatalf("TimeoutMS = %v, want %d", l.TimeoutMS, DefaultTimeoutMS)
	}
	if l.MaxHeapBytes == nil || *l.MaxHeapBytes != 256<<20 {
		t.Fatalf("MaxHeapBytes = %v, want 256MiB", l.MaxHeapBytes)
	}

	// A caller that edits one result must not change the next.
	*l.TimeoutMS = 1
	if got := DefaultLimits(); *got.TimeoutMS != DefaultTimeoutMS {
		t.Fatalf("DefaultLimits shares state: TimeoutMS = %d", *got.TimeoutMS)
	}
	if zero := (Limits{}); zero.TimeoutMS != nil || zero.MaxHeapBytes != nil {
		t.Fatal("the zero Limits must stay unbounded")
	}
}

// TestStartRunRestartsTimeoutAndSteps checks that StartRun restarts the clock and step count.
func TestStartRunRestartsTimeoutAndSteps(t *testing.T) {
	steps := uint64(1000)
	v := New(RunHost{}, Limits{MaxSteps: &steps}, NewStrings())
	v.Host.Meter.Steps = 999
	v.Start = v.Start.Add(-1 << 40)
	v.StartRun()
	if v.Host.Meter.Steps != 0 {
		t.Fatalf("Steps = %d after StartRun, want 0", v.Host.Meter.Steps)
	}
	if since := v.elapsed(); since > 1<<32 {
		t.Fatalf("elapsed = %v after StartRun, want near zero", since)
	}
}
