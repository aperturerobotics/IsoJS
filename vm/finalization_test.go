package vm

import (
	"math/rand/v2"
	"slices"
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
	if d.ready.live != 1 || v.Jobs.Len() != 1 {
		t.Errorf("after the target died, %d values are ready and %d jobs queued, want 1 and 1", d.ready.live, v.Jobs.Len())
	}
}

// TestFinalizationForgetsDeadReadyToken checks that a token which dies after
// its target, before the cleanup, leaves the cleanup due and gives up its slot.
func TestFinalizationForgetsDeadReadyToken(t *testing.T) {
	// Collect the target while a global still names the token.
	v := New(RunHost{}, Limits{}, NewStrings())
	registry := v.NewFinalizationRegistry(NoID, UndefValue())
	token := v.Alloc(NewObj(NoID, ObjPlain))
	v.Globals = append(v.Globals, registry, ObjValue(token))
	d := v.Heap.Get(registry.Obj()).Finalization()
	v.RegisterFinalization(d, v.Alloc(NewObj(NoID, ObjPlain)), UndefValue(), token)
	v.collect()
	if d.ready.live != 1 || d.registered.live != 0 {
		t.Fatalf("%d values are ready and %d registered, want 1 and 0", d.ready.live, d.registered.live)
	}

	// Collect the token, then give its slot to a new object.
	v.Globals = v.Globals[:1]
	v.collect()
	if _, err := v.CollectStats(); err != nil {
		t.Fatal(err)
	}
	for id := NoID; id != token; {
		if id = v.Alloc(NewObj(NoID, ObjPlain)); int(id) == v.Heap.Len()-1 {
			t.Fatalf("no new object took the token's slot %d", token)
		}
	}
	if d.Unregister(token) || d.ready.live != 1 {
		t.Error("the object in the dead token's slot unregistered the cleanup")
	}
}

// TestFinalizationListsMatchModel applies random operations to a registry and
// to a plain slice searched from the front, and checks that both agree on what
// each unregister reports and on every value a cleanup takes.
func TestFinalizationListsMatchModel(t *testing.T) {
	// A model entry is due once its target died.
	type entry struct {
		target, token Id
		held          float64
	}
	for seed := range uint64(50) {
		rng := rand.New(rand.NewPCG(seed, 1))
		d := &FinalizationData{}
		var registered, ready []entry
		for step := range 4000 {
			// Tokens are few, so chains are long and cross both lists.
			token := Id(rng.IntN(12))
			switch op := rng.IntN(100); {
			case op < 60:
				if token > 8 {
					token = NoID
				}
				e := entry{Id(100 + rng.IntN(200)), token, float64(step)}
				registered = append(registered, e)
				d.registered.add(e.target, NumValue(e.held), e.token)
			case op < 64:
				match := func(e entry) bool { return e.token == token }
				want := slices.ContainsFunc(registered, match) || slices.ContainsFunc(ready, match)
				registered, ready = slices.DeleteFunc(registered, match), slices.DeleteFunc(ready, match)
				if got := d.Unregister(token); got != want {
					t.Fatalf("seed %d step %d: unregister = %v, want %v", seed, step, got, want)
				}
			case op < 97:
				if len(ready) == 0 {
					break
				}
				if got := d.ready.take(); got != NumValue(ready[0].held) {
					t.Fatalf("seed %d step %d: took %v, want %v", seed, step, got, ready[0].held)
				}
				ready = ready[1:]
			default:
				// A collection misses a third of the targets and one token.
				cut := Id(rng.IntN(3))
				live := func(id Id) bool { return id != token && (id < 100 || id%3 != cut) }
				for i := range ready {
					if ready[i].token == token {
						ready[i].token = NoID
					}
				}
				var stay []entry
				for _, e := range registered {
					if e.token == token {
						e.token = NoID
					}
					if live(e.target) {
						stay = append(stay, e)
					} else {
						ready = append(ready, e)
					}
				}
				registered = stay
				d.prune(live)
			}
			if d.registered.live != len(registered) || d.ready.live != len(ready) {
				t.Fatalf("seed %d step %d: %d registered and %d ready, want %d and %d", seed, step, d.registered.live, d.ready.live, len(registered), len(ready))
			}
		}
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
