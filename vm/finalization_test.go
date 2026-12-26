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
