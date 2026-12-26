package vm

import (
	"strings"
	"testing"
)

// cleanupDrivers names each driver that stops at an interrupt.
var cleanupDrivers = map[string]func(*Vm, Id) error{
	"RunJobsUntil": func(v *Vm, p Id) error { return v.RunJobsUntil(ObjValue(p)) },
	"DriveUntil":   func(v *Vm, p Id) error { return driveError(v, v.DriveUntil(p)) },
	"Drive":        func(v *Vm, _ Id) error { return driveError(v, v.Drive()) },
}

// driveError returns the error r holds, or nil.
func driveError(v *Vm, r Res) error {
	if r.IsErr {
		return v.Throw(r.Err)
	}
	return nil
}

// TestFinalizationForgetsDeadToken checks that a collection which frees an
// unregister token leaves its registration in place without it, so the object
// that takes the token's slot cannot unregister the target.
func TestFinalizationForgetsDeadToken(t *testing.T) {
	// Register a target a global names with a token nothing names.
	v := New(RunHost{}, Limits{}, NewStrings())
	registry := v.NewFinalizationRegistry(NoID, UndefValue())
	target := v.Alloc(NewObj(NoID, ObjPlain))
	token := v.Alloc(NewObj(NoID, ObjPlain))
	v.Globals = append(v.Globals, registry, ObjValue(target))
	d := v.Heap.Get(registry.Obj()).Finalization()
	v.RegisterFinalization(d, target, UndefValue(), token)

	// Collect, then give the token's slot to a new object.
	v.collect()
	if _, err := v.CollectStats(); err != nil {
		t.Fatal(err)
	}
	if id := v.Alloc(NewObj(NoID, ObjPlain)); id != token {
		t.Fatalf("new object = %d, want the token's slot %d", id, token)
	}
	if d.Unregister(token) {
		t.Error("the object in the dead token's slot unregistered the target")
	}

	// The registration is still there: dropping the target makes it due.
	v.Globals = v.Globals[:1]
	v.collect()
	if len(d.ready) != 1 || v.Jobs.Len() != 1 {
		t.Errorf("after the target died, %d values are ready and %d jobs queued, want 1 and 1", len(d.ready), v.Jobs.Len())
	}
}

// TestFinalizationJobDroppedByInterrupt checks that an interrupt which stops
// the driver before it runs a taken cleanup job loses no value: a later
// collection queues another job for them.
func TestFinalizationJobDroppedByInterrupt(t *testing.T) {
	// Each driver takes the job, then finds the interrupt.
	for name, drive := range cleanupDrivers {
		t.Run(name, func(t *testing.T) {
			// Make three values ready.
			v := New(RunHost{}, Limits{}, NewStrings())
			calls := 0
			callback := v.NewNativeFunc("cleanup", func(*Vm, Value, []Value) Res {
				calls++
				return Ok(UndefValue())
			})
			registry := v.NewFinalizationRegistry(NoID, callback)
			pending := v.NewPromise()
			v.Globals = append(v.Globals, registry, ObjValue(pending))
			d := v.Heap.Get(registry.Obj()).Finalization()
			for range 3 {
				v.RegisterFinalization(d, v.Alloc(NewObj(NoID, ObjPlain)), UndefValue(), NoID)
			}
			v.collect()

			// The interrupt ends the run before the first call.
			v.Interrupt()
			if err := drive(v, pending); err == nil || calls != 0 {
				t.Fatalf("interrupted run = %v after %d calls, want an error after none", err, calls)
			}

			// The next collection makes them due again.
			v.ClearInterrupt()
			v.collect()
			if err := drive(v, pending); err != nil || calls != 3 {
				t.Fatalf("next run = %v after %d calls, want 3", err, calls)
			}
		})
	}
}

// TestFinalizationLastCallbackInterrupted checks that an interrupt inside the
// only callback of the last queued job is the driver's error, while an
// ordinary error that callback throws is dropped.
func TestFinalizationLastCallbackInterrupted(t *testing.T) {
	for name, drive := range cleanupDrivers {
		for _, interrupt := range []bool{true, false} {
			label := name + "/throw"
			if interrupt {
				label = name + "/interrupt"
			}
			t.Run(label, func(t *testing.T) {
				// Make one value ready, so no later callback or job meets the
				// interrupt.
				v := New(RunHost{}, Limits{}, NewStrings())
				calls := 0
				callback := v.NewNativeFunc("cleanup", func(m *Vm, _ Value, _ []Value) Res {
					calls++
					if interrupt {
						m.Interrupt()
						return ErrRes(*m.tick())
					}
					return ErrRes(NumValue(1))
				})
				registry := v.NewFinalizationRegistry(NoID, callback)
				pending := v.NewPromise()
				v.Globals = append(v.Globals, registry, ObjValue(pending))
				d := v.Heap.Get(registry.Obj()).Finalization()
				v.RegisterFinalization(d, v.Alloc(NewObj(NoID, ObjPlain)), UndefValue(), NoID)
				v.collect()
				if v.Jobs.Len() != 1 {
					t.Fatalf("%d jobs queued, want the cleanup job alone", v.Jobs.Len())
				}

				// Only the interrupt reaches the driver's caller.
				err := drive(v, pending)
				if calls != 1 {
					t.Fatalf("%d calls, want 1", calls)
				}
				if interrupt && (err == nil || !strings.Contains(err.Error(), "interrupted")) {
					t.Errorf("interrupted run = %v, want an interruption", err)
				}
				if !interrupt && err != nil {
					t.Errorf("run whose callback threw = %v, want no error", err)
				}
				if d.queued {
					t.Error("the registry still counts its job as queued")
				}
			})
		}
	}
}
