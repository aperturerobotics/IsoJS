package vm

import "testing"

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
	for name, drive := range map[string]func(*Vm, Id) error{
		"RunJobsUntil": func(v *Vm, p Id) error { return v.RunJobsUntil(ObjValue(p)) },
		"DriveUntil": func(v *Vm, p Id) error {
			if r := v.DriveUntil(p); r.IsErr {
				return v.Throw(r.Err)
			}
			return nil
		},
	} {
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
