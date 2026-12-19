package vm

import (
	"reflect"
	"strings"
	"testing"
)

// ---------- helpers ----------

// installThen gives Promise.prototype a callable then, so built-in promises are
// recognized as thenables the way the promise built-ins arrange it.
func installThen(v *Vm) Value {
	then := v.NativeFunction("then", 2, func(m *Vm, this Value, args []Value, _ Id) (Value, error) {
		d := m.NewPromise()
		m.PerformThen(this.Obj(), Reaction{Kind: ReactionThen, OnFul: Arg(args, 0), OnRej: Arg(args, 1), Derived: d})
		return ObjValue(d), nil
	}, UndefValue())
	v.DefineHidden(v.Realm.PromiseProto, v.Names.Then, then)
	return then
}

// pdata returns the promise state of p.
func pdata(t *testing.T, v *Vm, p Id) *PromiseData {
	t.Helper()
	pd := v.Heap.Get(p).Promise()
	if pd == nil {
		t.Fatalf("object %d is not a promise", p)
	}
	return pd
}

// wantFulfilled fails unless p is fulfilled with the number n.
func wantFulfilled(t *testing.T, v *Vm, p Id, n float64) {
	t.Helper()
	pd := pdata(t, v, p)
	if pd.Status != PromiseFulfilled || pd.Value.Kind != KindNum || pd.Value.Num != n {
		t.Fatalf("promise status=%d value=%+v, want fulfilled with %v", pd.Status, pd.Value, n)
	}
}

// wantRejected fails unless p is rejected with exactly reason.
func wantRejected(t *testing.T, v *Vm, p Id, reason Value) {
	t.Helper()
	pd := pdata(t, v, p)
	if pd.Status != PromiseRejected || !v.SameValue(pd.Value, reason) {
		t.Fatalf("promise status=%d value=%+v, want rejected with %+v", pd.Status, pd.Value, reason)
	}
}

// wantPending fails unless p is still pending.
func wantPending(t *testing.T, v *Vm, p Id) {
	t.Helper()
	if s := pdata(t, v, p).Status; s != PromisePending {
		t.Fatalf("promise status=%d, want pending", s)
	}
}

// runJobs drains the microtask queue, failing on a fatal error.
func runJobs(t *testing.T, v *Vm) {
	t.Helper()
	if err := v.RunJobs(); err != nil {
		t.Fatalf("RunJobs: %v", err)
	}
}

// recorder returns a native function that appends its first argument to got and returns it.
func recorder(v *Vm, got *[]Value) Value {
	return nativeFn(v, func(m *Vm, _ Value, args []Value, _ Id) Res {
		a := Arg(args, 0)
		*got = append(*got, a)
		return Ok(a)
	})
}

// thrower returns a native function that throws reason.
func thrower(v *Vm, reason Value) Value {
	return nativeFn(v, func(*Vm, Value, []Value, Id) Res { return ErrRes(reason) })
}

// returning returns a native function that returns val.
func returning(v *Vm, val Value) Value {
	return nativeFn(v, func(*Vm, Value, []Value, Id) Res { return Ok(val) })
}

// callFn calls proto as a fresh closure with receiver this and args.
func callFn(t *testing.T, v *Vm, proto *FuncProto, this Value, args ...Value) Value {
	t.Helper()
	return mustOk(t, v, v.Call(closureOf(v, proto), this, args))
}

// asPromise returns the promise id of val, failing if val is not a promise.
func asPromise(t *testing.T, v *Vm, val Value) Id {
	t.Helper()
	if val.Kind != KindObj || v.Heap.Get(val.Obj()).Kind != ObjPromise {
		t.Fatalf("expected a promise, got %+v", val)
	}
	return val.Obj()
}

// iterParts reads value and done from an iterator result object.
func iterParts(t *testing.T, v *Vm, val Value) (Value, bool) {
	t.Helper()
	if val.Kind != KindObj {
		t.Fatalf("expected an iterator result object, got %+v", val)
	}
	done := v.getObjProp(val.Obj(), v.Names.Done)
	if done.Kind != KindBool {
		t.Fatalf("iterator result has no boolean done: %+v", done)
	}
	return v.getObjProp(val.Obj(), v.Names.Value), done.Bool
}

// ---------- promise primitives ----------

// TestPromiseStatesAreIndependent makes more promises than one shared
// block holds, settles every other one, and checks each keeps its own state.
func TestPromiseStatesAreIndependent(t *testing.T) {
	v := NewDefault()
	ids := make([]Id, 3*propSlabLen/2)
	seen := map[*PromiseData]bool{}
	for i := range ids {
		ids[i] = v.NewPromise()
		pd := v.Heap.Get(ids[i]).Promise()
		if seen[pd] || pd.Status != PromisePending || pd.Value.Kind != KindUndef {
			t.Fatalf("promise %d: shared or not fresh: %+v", i, pd)
		}
		seen[pd] = true
	}
	for i := 0; i < len(ids); i += 2 {
		v.ResolvePromise(ids[i], NumValue(float64(i)))
	}
	for i, id := range ids {
		pd := v.Heap.Get(id).Promise()
		settled := pd.Status == PromiseFulfilled && pd.Value.Num == float64(i)
		if settled != (i%2 == 0) || i%2 == 1 && pd.Status != PromisePending {
			t.Fatalf("promise %d: %+v", i, pd)
		}
	}
}

func TestPromisePrimitives(t *testing.T) {
	v := NewDefault()
	p := v.NewPromise()
	obj := v.Heap.Get(p)
	if obj.Kind != ObjPromise || obj.Proto != v.Realm.PromiseProto || obj.Promise() == nil {
		t.Fatal("NewPromise must allocate a promise object on Promise.prototype")
	}
	if obj.Promise().Status != PromisePending || len(obj.Promise().Reactions) != 0 || obj.Promise().Handled {
		t.Fatal("a new promise is pending, unhandled, and has no reactions")
	}

	// Reactions on a pending promise wait without queuing jobs.
	r1 := Reaction{Kind: ReactionResolve, Target: v.NewPromise()}
	r2 := Reaction{Kind: ReactionResolve, Target: v.NewPromise()}
	v.AddReaction(p, r1)
	v.AddReaction(p, r2)
	if v.Jobs.Len() != 0 || len(pdata(t, v, p).Reactions) != 2 {
		t.Fatalf("pending reactions must wait: jobs=%d reactions=%d", v.Jobs.Len(), len(pdata(t, v, p).Reactions))
	}
	if pdata(t, v, p).Handled {
		t.Fatal("AddReaction on a pending promise does not mark it handled")
	}

	// Resolving takes the reactions and queues one fulfilled job per reaction, in order.
	v.ResolvePromise(p, NumValue(7))
	pd := pdata(t, v, p)
	if pd.Status != PromiseFulfilled || pd.Value.Num != 7 || pd.Reactions != nil {
		t.Fatalf("resolve: status=%d value=%v reactions=%v", pd.Status, pd.Value.Num, pd.Reactions)
	}
	if v.Jobs.Len() != 2 {
		t.Fatalf("resolve must queue 2 jobs, got %d", v.Jobs.Len())
	}
	for i, want := range []Reaction{r1, r2} {
		j := *v.Jobs.At(i)
		if j.Kind != JobReaction || j.Reaction.Target != want.Target || j.Outcome.IsErr || j.Outcome.Value.Num != 7 {
			t.Fatalf("job %d = %+v", i, j)
		}
	}

	// A settled promise ignores further resolution and rejection.
	v.ResolvePromise(p, NumValue(8))
	v.RejectPromise(p, NumValue(9))
	if pd.Status != PromiseFulfilled || pd.Value.Num != 7 || v.Jobs.Len() != 2 {
		t.Fatal("settling twice must have no effect")
	}

	// Reacting to a fulfilled promise queues a job at once and marks it handled.
	v.Jobs.Reset()
	r3 := Reaction{Kind: ReactionResolve, Target: v.NewPromise()}
	v.AddReaction(p, r3)
	if !pd.Handled || v.Jobs.Len() != 1 || v.Jobs.At(0).Outcome.IsErr || v.Jobs.At(0).Outcome.Value.Num != 7 ||
		v.Jobs.At(0).Reaction.Target != r3.Target || v.Jobs.At(0).Kind != JobReaction {
		t.Fatalf("reaction on a fulfilled promise: handled=%v jobs=%d", pd.Handled, v.Jobs.Len())
	}
	if len(pd.Reactions) != 0 {
		t.Fatal("a settled promise must not store reactions")
	}

	// Rejection mirrors resolution.
	v.Jobs.Reset()
	q := v.NewPromise()
	v.AddReaction(q, r1)
	reason := v.TypeError("nope")
	v.RejectPromise(q, reason)
	qd := pdata(t, v, q)
	if qd.Status != PromiseRejected || !v.SameValue(qd.Value, reason) || qd.Reactions != nil {
		t.Fatal("reject must record the reason and take the reactions")
	}
	if v.Jobs.Len() != 1 || !v.Jobs.At(0).Outcome.IsErr || !v.SameValue(v.Jobs.At(0).Outcome.Err, reason) || v.Jobs.At(0).Kind != JobReaction {
		t.Fatalf("reject must queue an error job, got %d jobs", v.Jobs.Len())
	}
	v.RejectPromise(q, NumValue(1))
	v.ResolvePromise(q, NumValue(2))
	if qd.Status != PromiseRejected || !v.SameValue(qd.Value, reason) || v.Jobs.Len() != 1 {
		t.Fatal("rejecting twice must have no effect")
	}
	v.Jobs.Reset()
	v.AddReaction(q, r2)
	if !qd.Handled || v.Jobs.Len() != 1 || !v.Jobs.At(0).Outcome.IsErr || !v.SameValue(v.Jobs.At(0).Outcome.Err, reason) {
		t.Fatalf("reaction on a rejected promise must queue an error job, got %d jobs", v.Jobs.Len())
	}

	// Non-promise objects are ignored by every primitive.
	v.Jobs.Reset()
	plain := v.NewObject()
	v.AddReaction(plain, r1)
	v.ResolvePromise(plain, NumValue(1))
	v.RejectPromise(plain, NumValue(1))
	if v.Jobs.Len() != 0 || v.Heap.Get(plain).Promise() != nil {
		t.Fatal("promise primitives must ignore non-promise objects")
	}
}

func TestEnqueueJobAndInbox(t *testing.T) {
	v := NewDefault()
	v.EnqueueJob(ThenableJob(3, UndefValue(), UndefValue()))
	v.EnqueueJob(Job{Kind: JobReaction, Reaction: Reaction{Target: 4}})
	if v.Jobs.Len() != 2 || v.Jobs.At(0).Reaction.Target != 3 || v.Jobs.At(1).Reaction.Target != 4 || v.Jobs.At(0).Kind != JobThenable {
		t.Fatalf("EnqueueJob must append in order: %+v", v.Jobs.Len())
	}
	v.EnqueueInbox(5, Settlement{Value: NumValue(1)})
	v.EnqueueInbox(6, Settlement{Err: NumValue(2), IsErr: true})
	if len(v.Inbox) != 2 || v.Inbox[0].Promise != 5 || v.Inbox[0].Settlement.Value.Num != 1 ||
		v.Inbox[1].Promise != 6 || !v.Inbox[1].Settlement.IsErr || v.Inbox[1].Settlement.Err.Num != 2 {
		t.Fatalf("EnqueueInbox must append in order: %+v", v.Inbox)
	}
}

// ---------- microtask jobs ----------

func TestJobThenable(t *testing.T) {
	v := NewDefault()
	thenable := ObjValue(v.NewObject())

	// A thenable that fulfills.
	p := v.NewPromise()
	var gotThis Value
	var gotArgc int
	fulfil := nativeFn(v, func(m *Vm, this Value, args []Value, _ Id) Res {
		gotThis, gotArgc = this, len(args)
		return m.Call(args[0], UndefValue(), []Value{NumValue(5)})
	})
	v.EnqueueJob(ThenableJob(p, thenable, fulfil))
	runJobs(t, v)
	wantFulfilled(t, v, p, 5)
	if gotThis.Obj() != thenable.Obj() || gotThis.Kind != KindObj || gotArgc != 2 {
		t.Fatal("then must be called on the thenable with resolve and reject")
	}

	// A thenable that rejects.
	p = v.NewPromise()
	reject := nativeFn(v, func(m *Vm, _ Value, args []Value, _ Id) Res {
		return m.Call(args[1], UndefValue(), []Value{NumValue(6)})
	})
	v.EnqueueJob(ThenableJob(p, thenable, reject))
	runJobs(t, v)
	wantRejected(t, v, p, NumValue(6))

	// A synchronous throw rejects the promise.
	p = v.NewPromise()
	boom := v.Error("boom")
	v.EnqueueJob(ThenableJob(p, thenable, thrower(v, boom)))
	runJobs(t, v)
	wantRejected(t, v, p, boom)

	// A throw after resolving is ignored.
	p = v.NewPromise()
	late := nativeFn(v, func(m *Vm, _ Value, args []Value, _ Id) Res {
		m.Call(args[0], UndefValue(), []Value{NumValue(1)})
		return ErrRes(NumValue(2))
	})
	v.EnqueueJob(ThenableJob(p, thenable, late))
	runJobs(t, v)
	wantFulfilled(t, v, p, 1)
}

func TestReactionProgramResolveAndUnknown(t *testing.T) {
	v := NewDefault()
	if v.runJob(&Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionProgram}, Outcome: Ok(NumValue(3))}, new(Value)) {
		t.Fatal("ReactionProgram must not fail")
	}
	if v.Outcome == nil || v.Outcome.IsErr || v.Outcome.Value.Num != 3 {
		t.Fatalf("ReactionProgram must record the outcome, got %+v", v.Outcome)
	}
	v.Outcome = nil
	v.runJob(&Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionProgram}, Outcome: ErrRes(NumValue(4))}, new(Value))
	if v.Outcome == nil || !v.Outcome.IsErr || v.Outcome.Err.Num != 4 {
		t.Fatalf("ReactionProgram must record a failed outcome, got %+v", v.Outcome)
	}

	// ReactionResolve settles the target the same way.
	a, b := v.NewPromise(), v.NewPromise()
	v.runJob(&Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionResolve, Target: a}, Outcome: Ok(NumValue(1))}, new(Value))
	v.runJob(&Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionResolve, Target: b}, Outcome: ErrRes(NumValue(2))}, new(Value))
	wantFulfilled(t, v, a, 1)
	wantRejected(t, v, b, NumValue(2))

	// Kinds runJob does not handle do nothing.
	before := v.Jobs.Len()
	if v.runJob(&Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionComb}, Outcome: Ok(NumValue(1))}, new(Value)) {
		t.Fatal("unhandled reaction kinds must not throw")
	}
	if v.Jobs.Len() != before {
		t.Fatal("unhandled reaction kinds must not queue work")
	}
}

func TestReactionThen(t *testing.T) {
	v := NewDefault()
	installThen(v)
	double := nativeFn(v, func(_ *Vm, _ Value, args []Value, _ Id) Res { return Ok(NumValue(args[0].Num * 2)) })
	then := func(src Res, ful, rej Value) Id {
		d := v.NewPromise()
		v.EnqueueJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionThen, OnFul: ful, OnRej: rej, Derived: d}, Outcome: src})
		runJobs(t, v)
		return d
	}

	// Handlers run with the settled value; the rejection handler recovers.
	wantFulfilled(t, v, then(Ok(NumValue(4)), double, UndefValue()), 8)
	wantFulfilled(t, v, then(ErrRes(NumValue(5)), UndefValue(), double), 10)

	// The fulfillment handler is not used for rejections and vice versa.
	wantRejected(t, v, then(ErrRes(NumValue(5)), double, UndefValue()), NumValue(5))
	wantFulfilled(t, v, then(Ok(NumValue(5)), UndefValue(), double), 5)

	// Missing (undefined or null) handlers pass the outcome through.
	wantFulfilled(t, v, then(Ok(NumValue(6)), NullValue(), NullValue()), 6)
	wantRejected(t, v, then(ErrRes(NumValue(7)), NullValue(), NullValue()), NumValue(7))

	// A throwing handler rejects the derived promise.
	boom := v.Error("boom")
	wantRejected(t, v, then(Ok(NumValue(1)), thrower(v, boom), UndefValue()), boom)
	wantRejected(t, v, then(ErrRes(NumValue(1)), UndefValue(), thrower(v, boom)), boom)

	// A handler returning a settled promise is adopted.
	inner := v.NewPromise()
	v.ResolvePromise(inner, NumValue(11))
	wantFulfilled(t, v, then(Ok(NumValue(1)), returning(v, ObjValue(inner)), UndefValue()), 11)

	// A handler returning a pending promise keeps the derived promise pending until it settles.
	inner = v.NewPromise()
	d := then(Ok(NumValue(1)), returning(v, ObjValue(inner)), UndefValue())
	wantPending(t, v, d)
	v.RejectPromise(inner, NumValue(12))
	runJobs(t, v)
	wantRejected(t, v, d, NumValue(12))

	// A handler returning a thenable is resolved through its then method.
	thenable := v.NewObject()
	v.Define(thenable, v.Names.Then, nativeFn(v, func(m *Vm, _ Value, args []Value, _ Id) Res {
		return m.Call(args[0], UndefValue(), []Value{NumValue(13)})
	}))
	wantFulfilled(t, v, then(Ok(NumValue(1)), returning(v, ObjValue(thenable)), UndefValue()), 13)

	// A handler returning the derived promise itself rejects with a TypeError.
	d = v.NewPromise()
	v.EnqueueJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionThen, OnFul: returning(v, ObjValue(d)), Derived: d}, Outcome: Ok(NumValue(1))})
	runJobs(t, v)
	if pd := pdata(t, v, d); pd.Status != PromiseRejected || v.Heap.Get(pd.Value.Obj()).Proto != v.Realm.TypeErrorProto {
		t.Fatal("self-resolution must reject with a TypeError")
	}
}

func TestReactionFinally(t *testing.T) {
	v := NewDefault()
	var calls int
	var cleanupThis Value
	var cleanupArgs int
	counting := func(ret Res) Value {
		return nativeFn(v, func(_ *Vm, this Value, args []Value, _ Id) Res {
			calls++
			cleanupThis, cleanupArgs = this, len(args)
			return ret
		})
	}
	finally := func(src Res, cleanup Value) Id {
		d := v.NewPromise()
		v.EnqueueJob(Job{Kind: JobReaction, Reaction: FinallyReaction(cleanup, d), Outcome: src})
		runJobs(t, v)
		return d
	}

	// A synchronous cleanup preserves the original outcome, ignoring its own return value.
	d := finally(Ok(NumValue(1)), counting(Ok(NumValue(99))))
	wantFulfilled(t, v, d, 1)
	if calls != 1 || cleanupThis.Kind != KindUndef || cleanupArgs != 0 {
		t.Fatalf("cleanup must be called once with no receiver or arguments: calls=%d this=%+v args=%d", calls, cleanupThis, cleanupArgs)
	}
	orig := v.Error("original")
	wantRejected(t, v, finally(ErrRes(orig), counting(Ok(UndefValue()))), orig)
	if calls != 2 {
		t.Fatal("cleanup must also run for rejections")
	}

	// A throwing cleanup overrides either outcome with its own error.
	boom := v.Error("cleanup failed")
	wantRejected(t, v, finally(Ok(NumValue(1)), counting(ErrRes(boom))), boom)
	wantRejected(t, v, finally(ErrRes(orig), counting(ErrRes(boom))), boom)

	// An asynchronous cleanup is awaited before the original outcome is restored.
	q := v.NewPromise()
	d = finally(Ok(NumValue(2)), counting(Ok(ObjValue(q))))
	wantPending(t, v, d)
	rs := pdata(t, v, q).Reactions
	if len(rs) != 1 || rs[0].Kind != ReactionResolve {
		t.Fatal("finally must pass the cleanup's outcome on through a resolve reaction")
	}
	if cr := pdata(t, v, rs[0].Target).Reactions; len(cr) != 1 || cr[0].Kind != ReactionRestore {
		t.Fatal("finally must restore the outcome once the cleaned promise settles")
	}
	v.ResolvePromise(q, NumValue(50))
	runJobs(t, v)
	wantFulfilled(t, v, d, 2)

	q = v.NewPromise()
	d = finally(ErrRes(orig), counting(Ok(ObjValue(q))))
	wantPending(t, v, d)
	v.ResolvePromise(q, NumValue(50))
	runJobs(t, v)
	wantRejected(t, v, d, orig)

	// An asynchronous cleanup that rejects overrides the original outcome.
	q = v.NewPromise()
	d = finally(Ok(NumValue(3)), counting(Ok(ObjValue(q))))
	wantPending(t, v, d)
	v.RejectPromise(q, NumValue(60))
	runJobs(t, v)
	wantRejected(t, v, d, NumValue(60))

	q = v.NewPromise()
	d = finally(ErrRes(orig), counting(Ok(ObjValue(q))))
	v.RejectPromise(q, NumValue(61))
	runJobs(t, v)
	wantRejected(t, v, d, NumValue(61))

	// An already settled cleanup promise restores on the next turn.
	q = v.NewPromise()
	v.ResolvePromise(q, NumValue(0))
	wantFulfilled(t, v, finally(Ok(NumValue(4)), counting(Ok(ObjValue(q)))), 4)

	// A thenable returned by the cleanup is awaited too.
	thenable := v.NewObject()
	var resolveLater Value
	v.Define(thenable, v.Names.Then, nativeFn(v, func(_ *Vm, _ Value, args []Value, _ Id) Res {
		resolveLater = args[0]
		return Ok(UndefValue())
	}))
	d = finally(Ok(NumValue(5)), counting(Ok(ObjValue(thenable))))
	wantPending(t, v, d)
	mustOk(t, v, v.Call(resolveLater, UndefValue(), []Value{NumValue(70)}))
	runJobs(t, v)
	wantFulfilled(t, v, d, 5)
}

func TestReactionRestore(t *testing.T) {
	v := NewDefault()
	restore := func(stored, cleanup Res) Id {
		d := v.NewPromise()
		var thrown Value
		v.runJob(&Job{Kind: JobReaction, Reaction: RestoreReaction(d, stored), Outcome: cleanup}, &thrown)
		return d
	}
	wantFulfilled(t, v, restore(Ok(NumValue(1)), Ok(NumValue(2))), 1)
	wantRejected(t, v, restore(ErrRes(NumValue(3)), Ok(NumValue(2))), NumValue(3))
	wantRejected(t, v, restore(Ok(NumValue(1)), ErrRes(NumValue(4))), NumValue(4))
	wantRejected(t, v, restore(ErrRes(NumValue(3)), ErrRes(NumValue(4))), NumValue(4))
}

// ---------- Drive ----------

func TestDriveStopsEarly(t *testing.T) {
	queued := func(v *Vm) {
		v.EnqueueJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionProgram}, Outcome: Ok(NumValue(1))})
	}

	// An existing outcome stops the driver before any job runs.
	v := NewDefault()
	queued(v)
	prev := Ok(NumValue(9))
	v.Outcome = &prev
	if r := v.Drive(); r.IsErr || v.Jobs.Len() != 1 || v.Outcome.Value.Num != 9 {
		t.Fatal("Drive must return at once when an outcome exists")
	}

	// A suspended run stays suspended.
	v = NewDefault()
	queued(v)
	v.Suspended = true
	if r := v.Drive(); r.IsErr || v.Jobs.Len() != 1 || v.Outcome != nil {
		t.Fatal("Drive must return at once when suspended")
	}

	// Suspend requests from the program or the host suspend the run.
	v = NewDefault()
	queued(v)
	v.SuspendWanted = true
	if r := v.Drive(); r.IsErr || !v.Suspended || v.Jobs.Len() != 1 {
		t.Fatal("SuspendWanted must suspend the run")
	}
	v = NewDefault()
	queued(v)
	v.Host.SuspendReq = true
	if r := v.Drive(); r.IsErr || !v.Suspended || v.Jobs.Len() != 1 {
		t.Fatal("Host.SuspendReq must suspend the run")
	}

	// A fatal error ends the drive with an error.
	v = NewDefault()
	queued(v)
	v.Fatal = &FatalError{Message: "dead"}
	if r := v.Drive(); !r.IsErr || v.Jobs.Len() != 1 || v.Suspended {
		t.Fatal("a fatal error must end Drive with an error")
	}
}

func TestDriveRunsJobsAndInbox(t *testing.T) {
	// Ready host tasks are polled into the inbox and delivered.
	v := NewDefault()
	p := v.NewPromise()
	v.AddReaction(p, Reaction{Kind: ReactionProgram})
	v.Host.ReadyTasks = []HostTask{{Promise: p, Settlement: Settlement{Value: NumValue(5)}}}
	if !v.Host.HasReady() {
		t.Fatal("HasReady must report ready tasks")
	}
	if r := v.Drive(); r.IsErr {
		t.Fatal("Drive failed")
	}
	if v.Outcome == nil || v.Outcome.IsErr || v.Outcome.Value.Num != 5 {
		t.Fatalf("outcome = %+v", v.Outcome)
	}
	if v.Host.HasReady() || len(v.Host.ReadyTasks) != 0 || len(v.Inbox) != 0 {
		t.Fatal("ready tasks must be drained")
	}

	// A failed settlement rejects the promise by default.
	v = NewDefault()
	p = v.NewPromise()
	v.AddReaction(p, Reaction{Kind: ReactionProgram})
	v.EnqueueInbox(p, Settlement{Err: NumValue(6), IsErr: true})
	v.Drive()
	if v.Outcome == nil || !v.Outcome.IsErr || v.Outcome.Err.Num != 6 {
		t.Fatalf("outcome = %+v", v.Outcome)
	}

	// OnSettle replaces the default delivery.
	v = NewDefault()
	p = v.NewPromise()
	var seen []Settlement
	var seenP Id
	v.Host.OnSettle = func(m *Vm, promise Id, s Settlement) {
		seen = append(seen, s)
		seenP = promise
		out := Ok(NumValue(77))
		m.Outcome = &out
	}
	v.EnqueueInbox(p, Settlement{Value: NumValue(8)})
	v.Drive()
	if len(seen) != 1 || seenP != p || seen[0].Value.Num != 8 {
		t.Fatalf("OnSettle must receive the settlement: %+v", seen)
	}
	wantPending(t, v, p)
	if v.Outcome.Value.Num != 77 {
		t.Fatal("OnSettle's effects must stand")
	}

	// Jobs run before inbox entries, in FIFO order.
	v = NewDefault()
	var order []float64
	rec := nativeFn(v, func(_ *Vm, _ Value, args []Value, _ Id) Res {
		order = append(order, args[0].Num)
		return Ok(UndefValue())
	})
	a, b := v.NewPromise(), v.NewPromise()
	v.AddReaction(a, Reaction{Kind: ReactionThen, OnFul: rec, Derived: v.NewPromise()})
	v.AddReaction(b, Reaction{Kind: ReactionThen, OnFul: rec, Derived: v.NewPromise()})
	v.EnqueueInbox(b, Settlement{Value: NumValue(2)})
	v.ResolvePromise(a, NumValue(1))
	v.Host.WaitingCnt = 1
	v.Drive()
	if len(order) != 2 || order[0] != 1 || order[1] != 2 {
		t.Fatalf("job order = %v", order)
	}
}

func TestDriveHostLaunchAndWaiting(t *testing.T) {
	// OnLaunch starts queued host calls; the run then waits on them.
	v := NewDefault()
	launched := 0
	v.Host.Queued = []Id{1, 2}
	v.Host.OnLaunch = func(m *Vm) {
		launched++
		m.Host.Queued = nil
		m.Host.WaitingCnt = 1
	}
	if r := v.Drive(); r.IsErr {
		t.Fatal("Drive failed")
	}
	if launched != 1 || v.Outcome != nil || !v.Host.Waiting() {
		t.Fatalf("launched=%d outcome=%+v", launched, v.Outcome)
	}

	// Without OnLaunch queued calls are dropped, and with nothing left the run deadlocks.
	v = NewDefault()
	v.Host.Queued = []Id{1}
	if r := v.Drive(); r.IsErr {
		t.Fatal("a deadlock is reported as the outcome, not as a Drive error")
	}
	if v.Host.Queued != nil {
		t.Fatal("queued calls must be cleared without OnLaunch")
	}
	if v.Outcome == nil || !v.Outcome.IsErr || !strings.Contains(v.describeThrown(v.Outcome.Err), "can never settle") {
		t.Fatalf("expected a deadlock outcome, got %+v", v.Outcome)
	}
	if v.Heap.Get(v.Outcome.Err.Obj()).Proto != v.Realm.ErrorProto {
		t.Fatal("the deadlock is an Error")
	}

	// Waiting on the host pauses the slice and returns without an outcome.
	slice := uint64(1 << 40)
	v = New(RunHost{}, Limits{SliceMS: &slice}, NewStrings())
	v.Host.WaitingCnt = 2
	if r := v.Drive(); r.IsErr || v.Outcome != nil {
		t.Fatal("waiting must return without an outcome")
	}
	if !v.Slice.Paused {
		t.Fatal("waiting must pause the slice")
	}
	if !v.Host.Waiting() {
		t.Fatal("Waiting must report outstanding work")
	}
	v.Host.WaitingCnt = 0
	if v.Host.Waiting() {
		t.Fatal("Waiting must be false with no outstanding work")
	}

	// Delivering an inbox entry starts a new slice.
	p := v.NewPromise()
	v.AddReaction(p, Reaction{Kind: ReactionProgram})
	v.Slice.Elapsed = 1234
	v.EnqueueInbox(p, Settlement{Value: NumValue(1)})
	v.Drive()
	if v.Slice.Paused || v.Slice.Elapsed != 0 {
		t.Fatal("an inbox delivery must restart the slice")
	}
	if v.Outcome == nil || v.Outcome.Value.Num != 1 {
		t.Fatal("the inbox entry must be delivered")
	}
}

func TestDriveLimitsAndJobErrors(t *testing.T) {
	// The step cap stops Drive at a job.
	zero := uint64(0)
	v := New(RunHost{}, Limits{MaxSteps: &zero}, NewStrings())
	v.EnqueueJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionProgram}, Outcome: Ok(NumValue(1))})
	if r := v.Drive(); !r.IsErr || v.Fatal == nil || v.Fatal.Kind != DiagnosticStepExceeded {
		t.Fatal("the step cap must end Drive")
	}
	if v.Outcome != nil {
		t.Fatal("the job must not run after the step cap")
	}

	// The timeout stops Drive at an inbox entry.
	v = New(RunHost{}, Limits{TimeoutMS: &zero}, NewStrings())
	p := v.NewPromise()
	v.EnqueueInbox(p, Settlement{Value: NumValue(1)})
	if r := v.Drive(); !r.IsErr || v.Fatal == nil || v.Fatal.Kind != DiagnosticTimeoutExceeded {
		t.Fatal("the timeout must end Drive")
	}
	wantPending(t, v, p)

	// A job that throws without a fatal error does not stop Drive.
	v = NewDefault()
	gen := asyncGen(v, &FuncProto{IsAsync: true, IsGen: true, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpInt, Imm: 1},
		{Code: OpYield},
		{Code: OpThrow},
	}})
	v.RunAsyncGenerator(gen, ReqNext, Ok(UndefValue()), false)
	v.EnqueueJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionAwaitGen, GenID: gen}, Outcome: Ok(NumValue(3))})
	if r := v.Drive(); r.IsErr {
		t.Fatal("a non-fatal job error must not end Drive")
	}
	if v.Outcome == nil || !v.Outcome.IsErr {
		t.Fatal("Drive must continue to the deadlock check")
	}

	// A job that hits a fatal error ends Drive with an error.
	v = NewDefault()
	oom := nativeFn(v, func(m *Vm, _ Value, _ []Value, _ Id) Res {
		m.OutOfMemory()
		return ErrRes(NumValue(0))
	})
	gen = asyncGen(v, &FuncProto{IsAsync: true, IsGen: true, Params: 1, Locals: 1, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpInt, Imm: 1},
		{Code: OpYield},
		{Code: OpGetLocal, A: 0},
		{Code: OpUndef},
		{Code: OpCall, A: 0},
		{Code: OpReturn},
	}}, oom)
	v.RunAsyncGenerator(gen, ReqNext, Ok(UndefValue()), false)
	v.EnqueueJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionAwaitGen, GenID: gen}, Outcome: Ok(NumValue(3))})
	if r := v.Drive(); !r.IsErr || v.Fatal == nil {
		t.Fatal("a fatal job error must end Drive")
	}
	if v.Outcome != nil {
		t.Fatal("a fatal job error must not record an outcome")
	}
}

func TestDriveAsyncProgram(t *testing.T) {
	v := NewDefault()
	host := v.NewPromise()
	fn := &FuncProto{IsAsync: true, Params: 1, Locals: 1, Code: []Op{
		{Code: OpGetLocal, A: 0},
		{Code: OpAwait},
		{Code: OpInt, Imm: 1},
		{Code: OpAdd},
		{Code: OpReturn},
	}}
	result := asPromise(t, v, callFn(t, v, fn, UndefValue(), ObjValue(host)))
	v.AddReaction(result, Reaction{Kind: ReactionProgram})
	v.EnqueueInbox(host, Settlement{Value: NumValue(41)})
	if r := v.Drive(); r.IsErr {
		t.Fatal("Drive failed")
	}
	if v.Outcome == nil || v.Outcome.IsErr || v.Outcome.Value.Num != 42 {
		t.Fatalf("outcome = %+v", v.Outcome)
	}
}

// ---------- async functions ----------

// awaitArg is an async function that returns its awaited argument plus one.
func awaitArg() *FuncProto {
	return &FuncProto{IsAsync: true, Params: 1, Locals: 1, Code: []Op{
		{Code: OpGetLocal, A: 0},
		{Code: OpAwait},
		{Code: OpInt, Imm: 1},
		{Code: OpAdd},
		{Code: OpReturn},
	}}
}

func TestAwaitPendingPromise(t *testing.T) {
	v := NewDefault()
	p := v.NewPromise()
	result := asPromise(t, v, callFn(t, v, awaitArg(), UndefValue(), ObjValue(p)))
	if result == p {
		t.Fatal("an async function returns its own promise")
	}
	wantPending(t, v, result)
	if len(v.Coroutines) != 1 || v.Coroutines[0].Saved == nil || v.Coroutines[0].Promise != result {
		t.Fatalf("the coroutine must be saved: %+v", v.Coroutines)
	}
	if !v.Coroutines[0].Saved.Started || !v.Coroutines[0].Saved.Parked {
		t.Fatal("an awaiting frame is saved as started")
	}
	if len(v.Frames) != 0 || len(v.Stack) != 0 {
		t.Fatalf("awaiting must unwind the stack: frames=%d stack=%d", len(v.Frames), len(v.Stack))
	}
	rs := pdata(t, v, p).Reactions
	if len(rs) != 1 || rs[0].Kind != ReactionAwait || rs[0].Coroutine != 0 {
		t.Fatalf("the awaited promise must get an await reaction: %+v", rs)
	}
	runJobs(t, v)
	wantPending(t, v, result)

	v.ResolvePromise(p, NumValue(41))
	runJobs(t, v)
	wantFulfilled(t, v, result, 42)
	if v.Coroutines[0].Saved != nil || v.Coroutines[0].Promise != NoID {
		t.Fatal("a settled coroutine must release its slot")
	}
	if len(v.freeCoroutines) != 1 || v.freeCoroutines[0] != 0 {
		t.Fatalf("free list = %v", v.freeCoroutines)
	}

	// The slot is reused by the next async call.
	q := v.NewPromise()
	result2 := asPromise(t, v, callFn(t, v, awaitArg(), UndefValue(), ObjValue(q)))
	if len(v.Coroutines) != 1 || len(v.freeCoroutines) != 0 || v.Coroutines[0].Promise != result2 || result2 == result {
		t.Fatal("a released coroutine slot must be reused")
	}
	v.ResolvePromise(q, NumValue(1))
	runJobs(t, v)
	wantFulfilled(t, v, result2, 2)

	// Two live coroutines get distinct slots.
	p1, p2 := v.NewPromise(), v.NewPromise()
	r1 := asPromise(t, v, callFn(t, v, awaitArg(), UndefValue(), ObjValue(p1)))
	r2 := asPromise(t, v, callFn(t, v, awaitArg(), UndefValue(), ObjValue(p2)))
	if len(v.Coroutines) != 2 {
		t.Fatalf("expected two coroutine slots, got %d", len(v.Coroutines))
	}
	v.ResolvePromise(p2, NumValue(20))
	v.ResolvePromise(p1, NumValue(10))
	runJobs(t, v)
	wantFulfilled(t, v, r1, 11)
	wantFulfilled(t, v, r2, 21)
}

func TestAwaitSettledAndPlainValues(t *testing.T) {
	v := NewDefault()

	// An already fulfilled promise resumes on the next job.
	p := v.NewPromise()
	v.ResolvePromise(p, NumValue(4))
	result := asPromise(t, v, callFn(t, v, awaitArg(), UndefValue(), ObjValue(p)))
	wantPending(t, v, result)
	if v.Jobs.Len() != 1 {
		t.Fatalf("awaiting a settled promise queues one job, got %d", v.Jobs.Len())
	}
	runJobs(t, v)
	wantFulfilled(t, v, result, 5)

	// A plain value is wrapped in a resolved promise.
	result = asPromise(t, v, callFn(t, v, awaitArg(), UndefValue(), NumValue(9)))
	wantPending(t, v, result)
	runJobs(t, v)
	wantFulfilled(t, v, result, 10)

	// A non-promise object is awaited as a value.
	plain := v.NewObject()
	fn := &FuncProto{IsAsync: true, Params: 1, Locals: 1, Code: []Op{{Code: OpGetLocal, A: 0}, {Code: OpAwait}, {Code: OpReturn}}}
	result = asPromise(t, v, callFn(t, v, fn, UndefValue(), ObjValue(plain)))
	runJobs(t, v)
	if pd := pdata(t, v, result); pd.Status != PromiseFulfilled || pd.Value.Obj() != plain || pd.Value.Kind != KindObj {
		t.Fatal("awaiting an object must resume with the object")
	}

	// An async function without await settles at once.
	fn = &FuncProto{IsAsync: true, Code: []Op{{Code: OpInt, Imm: 3}, {Code: OpReturn}}}
	wantFulfilled(t, v, asPromise(t, v, callFn(t, v, fn, UndefValue())), 3)
}

func TestAwaitRejections(t *testing.T) {
	v := NewDefault()

	// A rejection caught by try/catch resumes in the handler.
	caught := &FuncProto{IsAsync: true, Params: 1, Locals: 2, Code: []Op{
		{Code: OpInt, Imm: 7},
		{Code: OpSetLocal, A: 1},
		{Code: OpPushCatch, A: 7},
		{Code: OpGetLocal, A: 0},
		{Code: OpAwait},
		{Code: OpPopTry},
		{Code: OpReturn},
		// catch: the reason is on the stack; return the local to check the stack is intact.
		{Code: OpPop},
		{Code: OpGetLocal, A: 1},
		{Code: OpInt, Imm: 100},
		{Code: OpAdd},
		{Code: OpReturn},
	}}
	p := v.NewPromise()
	result := asPromise(t, v, callFn(t, v, caught, UndefValue(), ObjValue(p)))
	if len(v.HandlersRef()) != 0 {
		t.Fatal("awaiting must detach the frame's handlers")
	}
	if h := v.Coroutines[0].Saved.Handlers; len(h) != 1 || h[0].PC != 7 {
		t.Fatalf("the saved frame must keep its handler: %+v", h)
	}
	v.RejectPromise(p, v.Error("bad"))
	runJobs(t, v)
	wantFulfilled(t, v, result, 107)

	// The same function resolves normally when the promise fulfills.
	p = v.NewPromise()
	result = asPromise(t, v, callFn(t, v, caught, UndefValue(), ObjValue(p)))
	v.ResolvePromise(p, NumValue(3))
	runJobs(t, v)
	wantFulfilled(t, v, result, 3)

	// An uncaught rejection rejects the async function's promise.
	p = v.NewPromise()
	result = asPromise(t, v, callFn(t, v, awaitArg(), UndefValue(), ObjValue(p)))
	reason := v.Error("uncaught")
	v.RejectPromise(p, reason)
	runJobs(t, v)
	wantRejected(t, v, result, reason)

	// A throw after resuming rejects the promise too.
	throws := &FuncProto{IsAsync: true, Params: 1, Locals: 1, Code: []Op{
		{Code: OpGetLocal, A: 0},
		{Code: OpAwait},
		{Code: OpThrow},
	}}
	p = v.NewPromise()
	result = asPromise(t, v, callFn(t, v, throws, UndefValue(), ObjValue(p)))
	v.ResolvePromise(p, NumValue(13))
	runJobs(t, v)
	wantRejected(t, v, result, NumValue(13))
}

func TestAwaitNestedAndTopLevel(t *testing.T) {
	v := NewDefault()

	// An async function called from bytecode hands its promise to the caller, which keeps running.
	prog := program([]Op{
		{Code: OpClosure, A: 1},
		{Code: OpUndef},
		{Code: OpGetLocal, A: 0},
		{Code: OpCall, A: 1},
		{Code: OpInt, Imm: 5},
		{Code: OpNewArray, A: 2},
		{Code: OpReturn},
	}, 1, awaitArg())
	prog.Protos[0].Params = 1
	v.Load(prog)
	p := v.NewPromise()
	got := items(t, v, mustOk(t, v, v.Call(closureOf(v, prog.Protos[0]), UndefValue(), []Value{ObjValue(p)})))
	if len(got) != 2 || got[1].Num != 5 {
		t.Fatalf("the caller must continue after the await: %+v", got)
	}
	result := asPromise(t, v, got[0])
	wantPending(t, v, result)
	v.ResolvePromise(p, NumValue(1))
	runJobs(t, v)
	wantFulfilled(t, v, result, 2)

	// A nested async function rejected while unhandled hands back its rejected promise.
	prog = program([]Op{
		{Code: OpClosure, A: 1},
		{Code: OpUndef},
		{Code: OpCall, A: 0},
		{Code: OpReturn},
	}, 0, &FuncProto{IsAsync: true, Code: []Op{{Code: OpInt, Imm: 8}, {Code: OpThrow}}})
	v.Load(prog)
	result = asPromise(t, v, mustOk(t, v, v.Call(closureOf(v, prog.Protos[0]), UndefValue(), nil)))
	wantRejected(t, v, result, NumValue(8))

	// An await in an ordinary frame (top-level await) makes the frame a coroutine.
	top := &FuncProto{Params: 1, Locals: 1, Code: []Op{
		{Code: OpGetLocal, A: 0},
		{Code: OpAwait},
		{Code: OpInt, Imm: 2},
		{Code: OpMul},
		{Code: OpReturn},
	}}
	before := len(v.Coroutines) - len(v.freeCoroutines)
	p = v.NewPromise()
	result = asPromise(t, v, callFn(t, v, top, UndefValue(), ObjValue(p)))
	if len(v.Coroutines)-len(v.freeCoroutines) != before+1 {
		t.Fatal("top-level await must allocate a coroutine")
	}
	v.ResolvePromise(p, NumValue(21))
	runJobs(t, v)
	wantFulfilled(t, v, result, 42)
}

func TestResumeCoroutineDirect(t *testing.T) {
	// resume wraps the pointer-in, thrown-out form back into a Res.
	v := NewDefault()
	resume := func(c uint32, outcome Res) Res {
		if thrown, threw := v.resumeCoroutine(c, &outcome); threw {
			return ErrRes(thrown)
		}
		return Ok(UndefValue())
	}

	// Out-of-range and empty slots do nothing.
	if r := resume(99, Ok(NumValue(1))); r.IsErr || r.Value.Kind != KindUndef {
		t.Fatal("an unknown coroutine resumes as a no-op")
	}
	c := v.allocCoroutine(v.NewPromise())
	if r := resume(c, Ok(NumValue(1))); r.IsErr || len(v.Frames) != 0 {
		t.Fatal("a coroutine without a saved frame resumes as a no-op")
	}
	v.Coroutines[c].Saved = &SavedFrame{}
	if r := resume(c, Ok(NumValue(1))); r.IsErr || len(v.Frames) != 0 {
		t.Fatal("a saved record without a frame resumes as a no-op")
	}
	if v.restoreFrame(nil) {
		t.Fatal("restoreFrame(nil) must fail")
	}

	// Fulfilled and rejected outcomes resume the frame.
	p := v.NewPromise()
	result := asPromise(t, v, callFn(t, v, awaitArg(), UndefValue(), ObjValue(p)))
	co := v.Coroutines[len(v.Coroutines)-1]
	idx := uint32(len(v.Coroutines) - 1)
	if co.Promise != result {
		t.Fatal("expected the new coroutine in the last slot")
	}
	if r := resume(idx, Ok(NumValue(2))); r.IsErr || r.Value.Kind != KindUndef {
		t.Fatal("a resumed coroutine reports undefined")
	}
	wantFulfilled(t, v, result, 3)
	if resume(idx, Ok(NumValue(2))); pdata(t, v, result).Value.Num != 3 {
		t.Fatal("resuming a finished coroutine must not run it again")
	}

	p = v.NewPromise()
	result = asPromise(t, v, callFn(t, v, awaitArg(), UndefValue(), ObjValue(p)))
	idx = v.freeOrLast(result)
	if r := resume(idx, ErrRes(NumValue(4))); r.IsErr {
		t.Fatal("an uncaught rejection settles the promise, not the resume")
	}
	wantRejected(t, v, result, NumValue(4))

	// A fatal error unwinds through the coroutine and is reported.
	p = v.NewPromise()
	result = asPromise(t, v, callFn(t, v, awaitArg(), UndefValue(), ObjValue(p)))
	idx = v.freeOrLast(result)
	v.Fatal = &FatalError{Message: "fatal"}
	if r := resume(idx, ErrRes(NumValue(5))); !r.IsErr || r.Err.Num != 5 {
		t.Fatal("a fatal rejection must be reported")
	}
	wantRejected(t, v, result, NumValue(5))
	v.Fatal = nil

	// A fatal throw while running after resumption is reported.
	oom := nativeFn(v, func(m *Vm, _ Value, _ []Value, _ Id) Res {
		m.Fatal = &FatalError{Message: "fatal"}
		return ErrRes(NumValue(6))
	})
	fn := &FuncProto{IsAsync: true, Params: 2, Locals: 2, Code: []Op{
		{Code: OpGetLocal, A: 0},
		{Code: OpAwait},
		{Code: OpGetLocal, A: 1},
		{Code: OpUndef},
		{Code: OpCall, A: 0},
		{Code: OpReturn},
	}}
	p = v.NewPromise()
	result = asPromise(t, v, callFn(t, v, fn, UndefValue(), ObjValue(p), oom))
	idx = v.freeOrLast(result)
	if r := resume(idx, Ok(NumValue(0))); !r.IsErr || r.Err.Num != 6 {
		t.Fatal("a fatal throw after resuming must be reported")
	}
	v.Fatal = nil
}

// freeOrLast returns the coroutine slot owning promise p.
func (v *Vm) freeOrLast(p Id) uint32 {
	for i, c := range v.Coroutines {
		if c.Promise == p {
			return uint32(i)
		}
	}
	return uint32(len(v.Coroutines))
}

func TestSettleCoroutineEdges(t *testing.T) {
	v := NewDefault()
	v.settleCoroutine(42, Ok(NumValue(1)))
	if len(v.freeCoroutines) != 0 {
		t.Fatal("settling an unknown coroutine must do nothing")
	}
	c := v.allocCoroutine(NoID)
	v.settleCoroutine(c, Ok(NumValue(1)))
	if len(v.freeCoroutines) != 1 || v.Coroutines[c].Promise != NoID {
		t.Fatal("a coroutine without a promise still releases its slot")
	}
	p := v.NewPromise()
	c = v.allocCoroutine(p)
	if c != 0 || len(v.freeCoroutines) != 0 {
		t.Fatal("allocCoroutine must reuse the free slot")
	}
	v.settleCoroutine(c, ErrRes(NumValue(2)))
	wantRejected(t, v, p, NumValue(2))
	if v.coroutineResult(c).Kind != KindUndef {
		t.Fatal("a released coroutine has no result")
	}
}

// ---------- synchronous generators ----------

// gen creates a generator object by calling proto with receiver this and args.
func gen(t *testing.T, v *Vm, proto *FuncProto, this Value, args ...Value) Id {
	t.Helper()
	withReturnPaths(proto)
	g := callFn(t, v, proto, this, args...)
	if g.Kind != KindObj || v.Heap.Get(g.Obj()).Kind != ObjGenerator {
		t.Fatalf("expected a generator, got %+v", g)
	}
	return g.Obj()
}

// codeTargets lists the ops whose A is a bytecode offset.
var codeTargets = map[OpCode]bool{
	OpJump: true, OpJumpIfFalse: true, OpJumpIfTrue: true, OpJumpUnless: true,
	OpJumpUnlessI: true, OpJumpIfFalseKeep: true, OpJumpIfTrueKeep: true,
	OpJumpIfNotNullishKeep: true, OpJumpIfNotUndef: true, OpJumpNullish: true, OpOptChain: true,
	OpOptCall: true, OpPushCatch: true, OpPushFinally: true,
	OpJumpIfFalseLtLocal: true, OpJumpIfFalseLeLocal: true, OpJumpIfUnwalked: true, OpUnpackArray: true,
}

// withReturnPaths gives each targetless OpYield and OpYieldDrop in hand
// assembled proto the shape the compiler emits: an OpReturn follows it, as
// the path a return request runs, and next resumes past it. Jump targets are
// moved to match.
func withReturnPaths(proto *FuncProto) {
	// Map each old offset to its new one.
	moved := make([]uint32, len(proto.Code)+1)
	n := uint32(0)
	for i, op := range proto.Code {
		moved[i] = n
		n++
		if (op.Code == OpYield || op.Code == OpYieldDrop) && op.A == 0 {
			n++
		}
	}
	moved[len(proto.Code)] = n
	if int(n) == len(proto.Code) {
		return
	}

	// Copy the code with the return paths inserted and the targets moved.
	code := make([]Op, 0, n)
	for _, op := range proto.Code {
		if codeTargets[op.Code] {
			op.A = moved[op.A]
		}
		if (op.Code == OpYield || op.Code == OpYieldDrop) && op.A == 0 {
			op.A = uint32(len(code) + 2)
			code = append(code, op, Op{Code: OpReturn})
			continue
		}
		code = append(code, op)
	}
	proto.Code = code
}

// counterGen yields 1, then the value sent in plus 10, then returns 99.
func counterGen() *FuncProto {
	return &FuncProto{IsGen: true, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpInt, Imm: 1},
		{Code: OpYield},
		{Code: OpInt, Imm: 10},
		{Code: OpAdd},
		{Code: OpYield},
		{Code: OpPop},
		{Code: OpInt, Imm: 99},
		{Code: OpReturn},
	}}
}

// catchingGen yields 1 inside a try; it returns the value sent in, or records
// a caught exception with its recorder argument and returns that.
func catchingGen() *FuncProto {
	return &FuncProto{IsGen: true, IsAsync: false, Params: 1, Locals: 2, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpPushCatch, A: 5},
		{Code: OpInt, Imm: 1},
		{Code: OpYield},
		{Code: OpReturn},
		{Code: OpSetLocal, A: 1},
		{Code: OpPop},
		{Code: OpGetLocal, A: 0},
		{Code: OpUndef},
		{Code: OpGetLocal, A: 1},
		{Code: OpCall, A: 1},
		{Code: OpReturn},
	}}
}

func TestGeneratorStartAndNext(t *testing.T) {
	v := NewDefault()
	g := gen(t, v, counterGen(), UndefValue())
	obj := v.Heap.Get(g)
	if obj.Proto != v.Realm.GeneratorProto || obj.Gen().Status != GenSuspended || obj.Gen().Saved == nil || obj.Gen().Saved.Started {
		t.Fatal("a new generator is suspended and not started")
	}
	if obj.Gen().Saved.Frame.YieldPC != NoYield {
		t.Fatal("a new generator has not yielded")
	}
	if len(v.Frames) != 0 || len(v.Stack) != 0 {
		t.Fatal("starting a generator must leave the stack clean")
	}

	val, done, err := v.ResumeGenerator(g, 0, NumValue(123))
	if err != nil || done || val.Num != 1 {
		t.Fatalf("first next = %v %v %v", val, done, err)
	}
	if !obj.Gen().Saved.Started || obj.Gen().Status != GenSuspended || obj.Gen().Saved.Frame.YieldPC != 2 {
		t.Fatalf("after a yield the generator is started and suspended at the yield: %+v", obj.Gen().Saved.Frame)
	}
	val, done, err = v.ResumeGenerator(g, 0, NumValue(5))
	if err != nil || done || val.Num != 15 {
		t.Fatalf("second next = %v %v %v", val, done, err)
	}
	val, done, err = v.ResumeGenerator(g, 0, UndefValue())
	if err != nil || !done || val.Num != 99 {
		t.Fatalf("final next = %v %v %v", val, done, err)
	}
	if obj.Gen().Status != GenDone || obj.Gen().Saved != nil {
		t.Fatal("a finished generator is done")
	}
	if len(v.Frames) != 0 || len(v.Stack) != 0 {
		t.Fatalf("a finished generator must leave the stack clean: frames=%d stack=%d", len(v.Frames), len(v.Stack))
	}

	// A finished generator answers each mode without running.
	val, done, err = v.ResumeGenerator(g, 0, NumValue(1))
	if err != nil || !done || val.Kind != KindUndef {
		t.Fatal("next on a done generator is {undefined, done}")
	}
	val, done, err = v.ResumeGenerator(g, 1, NumValue(7))
	if err != nil || !done || val.Num != 7 {
		t.Fatal("return on a done generator returns its argument")
	}
	val, done, err = v.ResumeGenerator(g, 2, NumValue(8))
	if err == nil || err.Num != 8 || !done || val.Kind != KindUndef {
		t.Fatal("throw on a done generator throws its argument")
	}

	// A generator with no saved frame counts as done.
	g2 := gen(t, v, counterGen(), UndefValue())
	v.Heap.Get(g2).Gen().Saved = nil
	if val, done, err := v.ResumeGenerator(g2, 0, UndefValue()); err != nil || !done || val.Kind != KindUndef {
		t.Fatal("a generator without a saved frame is done")
	}
}

func TestGeneratorReturnAndThrow(t *testing.T) {
	v := NewDefault()

	// Unstarted generators close on return or throw without running.
	g := gen(t, v, counterGen(), UndefValue())
	val, done, err := v.ResumeGenerator(g, 1, NumValue(4))
	if err != nil || !done || val.Num != 4 || v.Heap.Get(g).Gen().Status != GenDone || v.Heap.Get(g).Gen().Saved != nil {
		t.Fatal("return on an unstarted generator closes it")
	}
	g = gen(t, v, counterGen(), UndefValue())
	val, done, err = v.ResumeGenerator(g, 2, NumValue(5))
	if err == nil || err.Num != 5 || !done || val.Kind != KindUndef || v.Heap.Get(g).Gen().Status != GenDone {
		t.Fatal("throw on an unstarted generator closes it and throws")
	}

	// Return on a started generator completes it with the value.
	g = gen(t, v, counterGen(), UndefValue())
	v.ResumeGenerator(g, 0, UndefValue())
	val, done, err = v.ResumeGenerator(g, 1, NumValue(6))
	if err != nil || !done || val.Num != 6 || v.Heap.Get(g).Gen().Status != GenDone {
		t.Fatalf("return on a started generator = %v %v %v", val, done, err)
	}
	if len(v.Stack) != 0 || len(v.Frames) != 0 {
		t.Fatal("return must leave the stack clean")
	}

	// An uncaught throw on a started generator completes it and throws.
	g = gen(t, v, counterGen(), UndefValue())
	v.ResumeGenerator(g, 0, UndefValue())
	val, done, err = v.ResumeGenerator(g, 2, NumValue(7))
	if err == nil || err.Num != 7 || !done || val.Kind != KindUndef || v.Heap.Get(g).Gen().Status != GenDone {
		t.Fatal("an uncaught throw finishes the generator")
	}

	// A throw caught inside the generator keeps it running.
	var got []Value
	rec := recorder(v, &got)
	g = gen(t, v, catchingGen(), UndefValue(), rec)
	v.ResumeGenerator(g, 0, UndefValue())
	e := v.Error("injected")
	val, done, err = v.ResumeGenerator(g, 2, e)
	if err != nil || !done || !v.SameValue(val, e) || len(got) != 1 || !v.SameValue(got[0], e) {
		t.Fatalf("caught throw = %v %v %v, recorded %v", val, done, err, got)
	}

	// The same generator returns the sent value when resumed normally.
	g = gen(t, v, catchingGen(), UndefValue(), rec)
	v.ResumeGenerator(g, 0, UndefValue())
	val, done, err = v.ResumeGenerator(g, 0, NumValue(31))
	if err != nil || !done || val.Num != 31 {
		t.Fatalf("next = %v %v %v", val, done, err)
	}

	// A body that throws while running reports the error.
	thrower := &FuncProto{IsGen: true, Code: []Op{{Code: OpGeneratorStart}, {Code: OpInt, Imm: 9}, {Code: OpThrow}}}
	g = gen(t, v, thrower, UndefValue())
	val, done, err = v.ResumeGenerator(g, 0, UndefValue())
	if err == nil || err.Num != 9 || !done || val.Kind != KindUndef || v.Heap.Get(g).Gen().Status != GenDone {
		t.Fatal("a throwing body ends the generator with the error")
	}
}

func TestGeneratorYieldVariants(t *testing.T) {
	v := NewDefault()
	this := NumValue(-1)

	// OpYield delivers the sent value; OpYieldDrop discards it. Each resumes
	// a next at its target A, here the return.
	mk := func(code OpCode) *FuncProto {
		return &FuncProto{IsGen: true, Code: []Op{
			{Code: OpGeneratorStart},
			{Code: OpInt, Imm: 1},
			{Code: code, A: 3},
			{Code: OpReturn},
		}}
	}
	for _, c := range []struct {
		code OpCode
		want float64
		fuel int32
	}{{OpYield, 55, 0}, {OpYieldDrop, -1, 0}, {OpYieldStar, 55, 1}} {
		g := gen(t, v, mk(c.code), this)
		val, done, err := v.ResumeGenerator(g, 0, UndefValue())
		if err != nil || done || val.Num != 1 {
			t.Fatalf("op %d: first next = %v %v %v", c.code, val, done, err)
		}
		fuel := v.Host.Meter.Fuel
		val, done, err = v.ResumeGenerator(g, 0, NumValue(55))
		if err != nil || !done || val.Num != c.want {
			t.Fatalf("op %d: resume returned %v, want %v", c.code, val.Num, c.want)
		}
		if got := v.Host.Meter.Fuel - fuel; got != c.fuel {
			t.Fatalf("op %d: resuming charged %d fuel, want %d", c.code, got, c.fuel)
		}
	}

	// Throw and return into a yield* do not charge the delegation fuel twice.
	g := gen(t, v, mk(OpYieldStar), this)
	v.ResumeGenerator(g, 0, UndefValue())
	fuel := v.Host.Meter.Fuel
	v.ResumeGenerator(g, 1, NumValue(1))
	if v.Host.Meter.Fuel-fuel != 1 {
		t.Fatal("re-entering a yield* charges one unit of fuel")
	}
}

func TestGeneratorErrors(t *testing.T) {
	v := NewDefault()

	// Non-generators are rejected.
	plain := v.NewObject()
	_, done, err := v.ResumeGenerator(plain, 0, UndefValue())
	if err == nil || !done || v.Heap.Get(err.Obj()).Proto != v.Realm.TypeErrorProto ||
		!strings.Contains(v.describeThrown(*err), "not a generator") {
		t.Fatal("ResumeGenerator must reject non-generators")
	}
	broken := v.Alloc(NewObj(v.Realm.GeneratorProto, ObjGenerator))
	if _, _, err := v.ResumeGenerator(broken, 0, UndefValue()); err == nil {
		t.Fatal("a generator object without state is not a generator")
	}

	// Re-entering a running generator is a TypeError.
	var g Id
	var resumeErr, collectErr *Value
	reenter := nativeFn(v, func(m *Vm, _ Value, _ []Value, _ Id) Res {
		_, _, resumeErr = m.ResumeGenerator(g, 0, UndefValue())
		var items []Value
		items, collectErr = m.CollectGenerator(g)
		if items != nil {
			t.Error("collecting a running generator yields nothing")
		}
		return Ok(NumValue(3))
	})
	proto := &FuncProto{IsGen: true, Params: 1, Locals: 1, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpGetLocal, A: 0},
		{Code: OpUndef},
		{Code: OpCall, A: 0},
		{Code: OpReturn},
	}}
	g = gen(t, v, proto, UndefValue(), reenter)
	val, done, err := v.ResumeGenerator(g, 0, UndefValue())
	if err != nil || !done || val.Num != 3 {
		t.Fatalf("outer next = %v %v %v", val, done, err)
	}
	for _, e := range []*Value{resumeErr, collectErr} {
		if e == nil || v.Heap.Get(e.Obj()).Proto != v.Realm.TypeErrorProto || !strings.Contains(v.describeThrown(*e), "already running") {
			t.Fatal("re-entering a running generator must throw a TypeError")
		}
	}
}

func TestGeneratorNestedCallAndSuspend(t *testing.T) {
	v := NewDefault()

	// A generator created from bytecode is handed to the caller.
	prog := program([]Op{
		{Code: OpClosure, A: 1},
		{Code: OpUndef},
		{Code: OpCall, A: 0},
		{Code: OpReturn},
	}, 0, counterGen())
	g := mustOk(t, v, runProgram(v, prog))
	if g.Kind != KindObj || v.Heap.Get(g.Obj()).Kind != ObjGenerator {
		t.Fatal("expected a generator from the nested call")
	}
	if val, done, err := v.ResumeGenerator(g.Obj(), 0, UndefValue()); err != nil || done || val.Num != 1 {
		t.Fatal("the nested generator must run")
	}

	// A resumable run can stop inside a generator at an entry pause.
	paused := &FuncProto{IsGen: true, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpEntryPause},
		{Code: OpInt, Imm: 5},
		{Code: OpReturn},
	}}
	gid := gen(t, v, paused, UndefValue())
	v.ResumableRun = true
	val, done, err := v.ResumeGenerator(gid, 0, UndefValue())
	if err != nil || done || val.Kind != KindUndef || !v.Suspended {
		t.Fatalf("an entry pause must suspend: %v %v %v", val, done, err)
	}
}

func TestGeneratorNonBaseFrames(t *testing.T) {
	v := NewDefault()

	// ResumeResult wraps yields and the completion as iterator results.
	g := gen(t, v, counterGen(), UndefValue())
	v.Stack = v.Stack[:0]
	if v.enterGenerator(g, Resume{Tag: ResumeResult}, false) {
		t.Fatal("an unstarted generator takes no sent value")
	}
	if f := v.Frames[len(v.Frames)-1]; f.IsBase || f.Kind.Tag != FrameKindGenerator || f.Kind.GenID != g || f.Base != 0 {
		t.Fatalf("enterGenerator must push a generator frame: %+v", f)
	}
	if v.Heap.Get(g).Gen().Status != GenRunning {
		t.Fatal("an entered generator is running")
	}
	if _, _, hasErr := v.Run(); hasErr {
		t.Fatal("run failed")
	}
	if len(v.Stack) != 1 {
		t.Fatalf("expected one iterator result, stack=%d", len(v.Stack))
	}
	val, done := iterParts(t, v, v.pop())
	if done || val.Num != 1 {
		t.Fatalf("yield result = %v %v", val, done)
	}
	if !v.enterGenerator(g, Resume{Tag: ResumeResult}, false) {
		t.Fatal("a generator at a yield takes a sent value")
	}
	v.push(NumValue(2))
	v.Run()
	val, done = iterParts(t, v, v.pop())
	if done || val.Num != 12 {
		t.Fatalf("second yield result = %v %v", val, done)
	}
	v.enterGenerator(g, Resume{Tag: ResumeResult}, false)
	v.push(UndefValue())
	v.Run()
	val, done = iterParts(t, v, v.pop())
	if !done || val.Num != 99 {
		t.Fatalf("completion result = %v %v", val, done)
	}
	if v.enterGenerator(g, Resume{Tag: ResumeResult}, false) || len(v.Frames) != 0 {
		t.Fatal("a finished generator cannot be entered")
	}

	// ResumeIter hands back raw values on completion.
	ret := &FuncProto{IsGen: true, Code: []Op{{Code: OpGeneratorStart}, {Code: OpInt, Imm: 4}, {Code: OpReturn}}}
	g = gen(t, v, ret, UndefValue())
	v.enterGenerator(g, Resume{Tag: ResumeIter}, false)
	v.Run()
	if top := v.pop(); top.Kind != KindNum || top.Num != 4 {
		t.Fatalf("ResumeIter completion = %+v", top)
	}

	// ResumeCollect keeps running and finally pushes the array.
	g = gen(t, v, counterGen(), UndefValue())
	arr := v.NewArray(nil)
	v.enterGenerator(g, Resume{Tag: ResumeCollect, CollectID: arr.Obj()}, false)
	v.Run()
	if top := v.pop(); top.Kind != KindObj || top.Obj() != arr.Obj() {
		t.Fatalf("ResumeCollect completion = %+v", top)
	}
	if got := v.Heap.Get(arr.Obj()).Items; len(got) != 2 || got[0].Num != 1 || got[1].Kind != KindNum || !(got[1].Num != got[1].Num) {
		t.Fatalf("collected = %+v", got)
	}

	// An uncaught throw in a non-base generator unwinds past it.
	thrower := &FuncProto{IsGen: true, Code: []Op{{Code: OpGeneratorStart}, {Code: OpInt, Imm: 9}, {Code: OpThrow}}}
	g = gen(t, v, thrower, UndefValue())
	v.enterGenerator(g, Resume{Tag: ResumeIter}, false)
	if _, thrown, hasErr := v.Run(); !hasErr || thrown.Num != 9 {
		t.Fatal("the throw must escape the run")
	}
	if v.Heap.Get(g).Gen().Status != GenDone {
		t.Fatal("the thrown generator is done")
	}

	// leaveGenerator and enterGenerator ignore objects that are not generators or not running.
	plain := v.NewObject()
	if v.enterGenerator(plain, Resume{}, true) {
		t.Fatal("enterGenerator must ignore non-generators")
	}
	v.leaveGenerator(plain, nil)
	g = gen(t, v, counterGen(), UndefValue())
	v.leaveGenerator(g, nil)
	if v.Heap.Get(g).Gen().Status != GenSuspended {
		t.Fatal("leaveGenerator must ignore a generator that is not running")
	}
}

func TestCollectGenerator(t *testing.T) {
	v := NewDefault()

	// Collect a fresh generator.
	g := gen(t, v, counterGen(), UndefValue())
	got, err := v.CollectGenerator(g)
	if err != nil || len(got) != 2 || got[0].Num != 1 {
		t.Fatalf("collected %+v %v", got, err)
	}
	// The second yield computes undefined + 10, which is NaN.
	if got[1].Kind != KindNum || got[1].Num == got[1].Num {
		t.Fatalf("second item = %+v", got[1])
	}
	if v.Heap.Get(g).Gen().Status != GenDone {
		t.Fatal("collecting runs the generator to completion")
	}
	if len(v.Stack) != 0 || len(v.Frames) != 0 {
		t.Fatal("collecting must leave the stack clean")
	}

	// A partly consumed generator yields its remaining values.
	g = gen(t, v, counterGen(), UndefValue())
	v.ResumeGenerator(g, 0, UndefValue())
	got, err = v.CollectGenerator(g)
	if err != nil || len(got) != 1 {
		t.Fatalf("collected %+v %v", got, err)
	}

	// A finished generator yields nothing.
	got, err = v.CollectGenerator(g)
	if err != nil || got != nil {
		t.Fatal("a done generator collects nothing")
	}
	g2 := gen(t, v, counterGen(), UndefValue())
	v.Heap.Get(g2).Gen().Saved.Parked = false
	if got, err := v.CollectGenerator(g2); err != nil || got != nil {
		t.Fatal("a generator without a frame collects nothing")
	}

	// Non-generators are errors.
	for _, id := range []Id{v.NewObject(), Id(v.Heap.Len() + 10)} {
		got, err := v.CollectGenerator(id)
		if err == nil || got != nil || v.Heap.Get(err.Obj()).Proto != v.Realm.TypeErrorProto {
			t.Fatalf("CollectGenerator(%d) must throw a TypeError", id)
		}
	}

	// A throwing generator reports the error.
	thrower := &FuncProto{IsGen: true, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpInt, Imm: 1},
		{Code: OpYield},
		{Code: OpInt, Imm: 9},
		{Code: OpThrow},
	}}
	g = gen(t, v, thrower, UndefValue())
	got, err = v.CollectGenerator(g)
	if err == nil || err.Num != 9 || got != nil {
		t.Fatal("a throwing generator must report its error")
	}

	// Async generators can be collected too.
	ag := asyncGen(v, &FuncProto{IsAsync: true, IsGen: true, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpInt, Imm: 1},
		{Code: OpYieldDrop},
		{Code: OpInt, Imm: 2},
		{Code: OpYieldDrop},
	}})
	got, err = v.CollectGenerator(ag)
	if err != nil || len(got) != 2 || got[0].Num != 1 || got[1].Num != 2 {
		t.Fatalf("collected async %+v %v", got, err)
	}
}

// ---------- async generators ----------

// asyncGen creates an async generator object by calling proto with args.
func asyncGen(v *Vm, proto *FuncProto, args ...Value) Id {
	withReturnPaths(proto)
	r := v.Call(closureOf(v, proto), UndefValue(), args)
	if r.IsErr || r.Value.Kind != KindObj {
		panic("asyncGen: call failed")
	}
	return r.Value.Obj()
}

func TestAsyncGenerators(t *testing.T) {
	v := NewDefault()
	var got []Value
	rec := recorder(v, &got)

	ag := asyncGen(v, catchingGen2(), rec)
	obj := v.Heap.Get(ag)
	if obj.Kind != ObjAsyncGenerator || obj.Proto != v.Realm.AsyncGeneratorProto || obj.AsyncGen() == nil {
		t.Fatal("an async generator function makes an async generator")
	}
	if obj.AsyncGen().State.Status != GenSuspended || obj.AsyncGen().State.Saved == nil || obj.AsyncGen().State.Saved.Started {
		t.Fatal("a new async generator is suspended and unstarted")
	}
	if !v.IsAsyncGenerator(ag) {
		t.Fatal("IsAsyncGenerator must recognize async generators")
	}
	if v.IsAsyncGenerator(v.NewObject()) || v.IsAsyncGenerator(Id(v.Heap.Len()+5)) {
		t.Fatal("IsAsyncGenerator must reject other ids")
	}
	if g := gen(t, v, counterGen(), UndefValue()); v.IsAsyncGenerator(g) {
		t.Fatal("a sync generator is not async")
	}
	if _, _, err := v.ResumeGenerator(ag, 0, UndefValue()); err == nil {
		t.Fatal("ResumeGenerator only drives sync generators")
	}

	// ReqNext runs to the first yield; the next ReqNext delivers its value.
	if r := v.RunAsyncGenerator(ag, ReqNext, Ok(NumValue(100)), false); r.IsErr {
		t.Fatal("first request failed")
	}
	if obj.AsyncGen().State.Status != GenSuspended || !obj.AsyncGen().State.Saved.Started {
		t.Fatal("the async generator must be suspended at its yield")
	}
	if r := v.RunAsyncGenerator(ag, ReqNext, Ok(NumValue(7)), false); r.IsErr {
		t.Fatal("second request failed")
	}
	if len(got) != 0 || obj.AsyncGen().State.Status != GenDone {
		t.Fatalf("the sent value completes the try block: recorded %+v", got)
	}
	ag = asyncGen(v, recordingGen(), rec)
	v.RunAsyncGenerator(ag, ReqNext, Ok(NumValue(100)), false)
	if len(got) != 0 {
		t.Fatal("an unstarted generator takes no sent value")
	}
	v.RunAsyncGenerator(ag, ReqNext, Ok(NumValue(7)), false)
	if len(got) != 1 || got[0].Num != 7 || v.Heap.Get(ag).AsyncGen().State.Status != GenDone {
		t.Fatalf("the sent value must reach the body: recorded %+v", got)
	}

	// ReqReturn completes the generator.
	got = nil
	ag = asyncGen(v, catchingGen2(), rec)
	v.RunAsyncGenerator(ag, ReqNext, Ok(UndefValue()), false)
	if r := v.RunAsyncGenerator(ag, ReqReturn, Ok(NumValue(3)), false); r.IsErr || r.Value.Kind != KindUndef {
		t.Fatal("return must complete without error")
	}
	if v.Heap.Get(ag).AsyncGen().State.Status != GenDone || len(got) != 0 {
		t.Fatal("return must finish the generator without running its body")
	}

	// ReqThrow is caught by the generator's handler.
	ag = asyncGen(v, catchingGen2(), rec)
	v.RunAsyncGenerator(ag, ReqNext, Ok(UndefValue()), false)
	if r := v.RunAsyncGenerator(ag, ReqThrow, ErrRes(NumValue(8)), false); r.IsErr {
		t.Fatal("a caught throw must not fail")
	}
	if len(got) != 1 || got[0].Num != 8 {
		t.Fatalf("the handler must see the thrown value: %+v", got)
	}

	// An uncaught ReqThrow fails and finishes the generator.
	ag = asyncGen(v, &FuncProto{IsAsync: true, IsGen: true, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpInt, Imm: 1},
		{Code: OpYield},
		{Code: OpReturn},
	}})
	v.RunAsyncGenerator(ag, ReqNext, Ok(UndefValue()), false)
	p := queueRequest(v, ag, ReqThrow, NumValue(9))
	if r := v.RunAsyncGenerator(ag, ReqThrow, Ok(NumValue(9)), false); r.IsErr {
		t.Fatal("an uncaught throw rejects the request, not the run")
	}
	requireRejected(t, v, p, 9, "an uncaught throw")
	if v.Heap.Get(ag).AsyncGen().State.Status != GenDone {
		t.Fatal("an uncaught throw finishes the generator")
	}

	// Awaited outcomes resume the body with the value, or throw into it.
	got = nil
	ag = asyncGen(v, recordingGen(), rec)
	v.RunAsyncGenerator(ag, ReqNext, Ok(UndefValue()), false)
	if r := v.RunAsyncGenerator(ag, ReqNext, Ok(NumValue(11)), true); r.IsErr {
		t.Fatal("an awaited value must resume the body")
	}
	if len(got) != 1 || got[0].Num != 11 {
		t.Fatalf("recorded %+v", got)
	}
	got = nil
	ag = asyncGen(v, catchingGen2(), rec)
	v.RunAsyncGenerator(ag, ReqNext, Ok(UndefValue()), false)
	if r := v.RunAsyncGenerator(ag, ReqNext, ErrRes(NumValue(12)), true); r.IsErr {
		t.Fatal("a caught awaited rejection must not fail")
	}
	if len(got) != 1 || got[0].Num != 12 {
		t.Fatalf("recorded %+v", got)
	}
	ag = asyncGen(v, &FuncProto{IsAsync: true, IsGen: true, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpInt, Imm: 1},
		{Code: OpYieldStar},
		{Code: OpReturn},
	}})
	v.RunAsyncGenerator(ag, ReqNext, Ok(UndefValue()), false)
	p = queueRequest(v, ag, ReqNext, UndefValue())
	fuel := v.Host.Meter.Fuel
	if r := v.RunAsyncGenerator(ag, ReqNext, ErrRes(NumValue(13)), true); r.IsErr {
		t.Fatal("an uncaught awaited rejection rejects the request, not the run")
	}
	requireRejected(t, v, p, 13, "an uncaught awaited rejection")
	if v.Host.Meter.Fuel != fuel {
		t.Fatal("resuming from an await does not charge yield* fuel")
	}

	// A body that throws after resuming fails.
	ag = asyncGen(v, &FuncProto{IsAsync: true, IsGen: true, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpInt, Imm: 1},
		{Code: OpYield},
		{Code: OpThrow},
	}})
	v.RunAsyncGenerator(ag, ReqNext, Ok(UndefValue()), false)
	p = queueRequest(v, ag, ReqNext, NumValue(14))
	if r := v.RunAsyncGenerator(ag, ReqNext, Ok(NumValue(14)), false); r.IsErr {
		t.Fatal("a throwing body rejects the request, not the run")
	}
	requireRejected(t, v, p, 14, "a throwing body")

	// ReactionAwaitGen resumes the generator from a job.
	got = nil
	ag = asyncGen(v, recordingGen(), rec)
	v.RunAsyncGenerator(ag, ReqNext, Ok(UndefValue()), false)
	v.EnqueueJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionAwaitGen, GenID: ag}, Outcome: Ok(NumValue(15))})
	runJobs(t, v)
	if len(got) != 1 || got[0].Num != 15 {
		t.Fatalf("ReactionAwaitGen must resume the generator: %+v", got)
	}
}

// queueRequest queues a request of kind with val on async generator g, as
// AsyncGenerator.prototype.next does before running the body, and returns
// its promise.
func queueRequest(v *Vm, g Id, kind uint8, val Value) Id {
	p := v.NewPromise()
	a := v.Heap.Get(g).AsyncGen()
	a.Queue = append(a.Queue, AsyncGenRequest{Kind: kind, Value: val, Promise: p})
	return p
}

// requireRejected fails unless promise p is rejected with number n.
func requireRejected(t *testing.T, v *Vm, p Id, n float64, what string) {
	t.Helper()
	pd := v.Heap.Get(p).Promise()
	if pd.Status != PromiseRejected || pd.Value.Num != n {
		t.Fatalf("%s must reject its request with %v: %+v", what, n, pd)
	}
}

// recordingGen is an async generator that yields 1 and passes the value sent
// in to its recorder argument.
func recordingGen() *FuncProto {
	return &FuncProto{IsAsync: true, IsGen: true, Params: 1, Locals: 2, Code: []Op{
		{Code: OpGeneratorStart},
		{Code: OpInt, Imm: 1},
		{Code: OpYield},
		{Code: OpSetLocal, A: 1},
		{Code: OpPop},
		{Code: OpGetLocal, A: 0},
		{Code: OpUndef},
		{Code: OpGetLocal, A: 1},
		{Code: OpCall, A: 1},
		{Code: OpReturn},
	}}
}

// catchingGen2 is catchingGen as an async generator.
func catchingGen2() *FuncProto {
	p := catchingGen()
	p.IsAsync = true
	return p
}

func TestDeliverAbruptAndDelegate(t *testing.T) {
	// A return delivered at a yield resumes at the return path after it,
	// which completes the frame and hands the value to the caller.
	v := NewDefault()
	g := gen(t, v, counterGen(), UndefValue())
	v.ResumeGenerator(g, 0, UndefValue())
	v.Stack = v.Stack[:0]
	v.enterGenerator(g, Resume{Tag: ResumeIter}, false)
	handled, _, errVal, isErr := v.deliverAbrupt(ReqReturn, NumValue(6))
	if !handled || isErr || errVal.Kind != KindUndef {
		t.Fatal("a return into a non-base frame is handled")
	}
	if _, _, hasErr := v.Run(); hasErr {
		t.Fatal("the return path must not throw")
	}
	if top := v.pop(); top.Num != 6 || v.Heap.Get(g).Gen().Status != GenDone {
		t.Fatal("the return value goes to the caller")
	}
	// A throw delivered into a frame with no handler unwinds it.
	g = gen(t, v, counterGen(), UndefValue())
	v.ResumeGenerator(g, 0, UndefValue())
	v.enterGenerator(g, Resume{Tag: ResumeIter}, true)
	handled, _, errVal, isErr = v.deliverAbrupt(ReqThrow, NumValue(7))
	if handled || !isErr || errVal.Num != 7 {
		t.Fatal("an uncaught throw is reported")
	}

	code := []Op{{Code: OpJump, A: 2}, {Code: OpNop}, {Code: OpYieldStar}, {Code: OpJump, A: 1}}
	cases := []struct{ at, want int }{
		{0, 2},   // a jump to a yield* resolves to the yield*
		{3, 3},   // a jump elsewhere stays put
		{1, 1},   // not a jump
		{-1, -1}, // out of range below
		{4, 4},   // out of range above
	}
	for _, c := range cases {
		if got := delegateContinue(code, c.at); got != c.want {
			t.Errorf("delegateContinue(%d) = %d, want %d", c.at, got, c.want)
		}
	}
	if delegateContinue([]Op{{Code: OpJump, A: 1}}, 0) != 0 {
		t.Error("a jump past the end stays put")
	}
	if delegateContinue(nil, 0) != 0 {
		t.Error("empty code stays put")
	}
}

// TestJobQueueReleaseClearsSlot checks that Release leaves a slot with every
// field set fully zero, as Add requires, so a field added to Job that Release
// does not clear fails here.
func TestJobQueueReleaseClearsSlot(t *testing.T) {
	// Fill every field of a job, in nested structs too, through reflection.
	var q JobQueue
	j := q.Add()
	var fill func(reflect.Value)
	fill = func(f reflect.Value) {
		switch f.Kind() {
		case reflect.Struct:
			for i := range f.NumField() {
				if f.Field(i).CanSet() {
					fill(f.Field(i))
				}
			}
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			f.SetUint(1)
		case reflect.Int, reflect.Int32, reflect.Int64:
			f.SetInt(1)
		case reflect.Float64:
			f.SetFloat(1)
		case reflect.Pointer:
			f.Set(reflect.New(f.Type().Elem()))
		default:
			t.Fatalf("job field of kind %v: teach this test and Release to clear it", f.Kind())
		}
	}
	fill(reflect.ValueOf(j).Elem())

	// Run it and check its slot is zero again.
	got := q.Take()
	q.Release()
	if !reflect.ValueOf(*got).IsZero() {
		t.Fatalf("released slot not zero: %+v", *got)
	}
}

// TestJobQueueReusesItsArray checks the queue stays FIFO across wraps and
// growth, that a running job keeps its slot while the jobs it enqueues and
// runs nested grow the ring, and that a chain of jobs each enqueueing the
// next reuses the same slots without allocating.
func TestJobQueueReusesItsArray(t *testing.T) {
	// take runs the oldest job with f nested inside it and returns its target.
	var q JobQueue
	take := func(f func()) Id {
		job := q.Take()
		got := job.Reaction.Target
		if f != nil {
			f()
		}
		if job.Reaction.Target != got {
			t.Fatalf("running job changed from %d to %d", got, job.Reaction.Target)
		}
		q.Release()
		return got
	}

	// FIFO order holds while the head wraps around the ring.
	for i := range 4 {
		q.Push(Job{Reaction: Reaction{Target: Id(i)}})
	}
	for want := range 2 {
		if got := take(nil); got != Id(want) {
			t.Fatalf("take %d: got %d", want, got)
		}
	}
	for i := 4; i < 8; i++ {
		q.Push(Job{Reaction: Reaction{Target: Id(i)}})
	}
	for want := 2; want < 8; want++ {
		if got := take(nil); got != Id(want) {
			t.Fatalf("take %d: got %d", want, got)
		}
	}
	if q.Len() != 0 || len(q.buf) != 8 {
		t.Fatalf("drained queue: %d jobs in %d slots", q.Len(), len(q.buf))
	}

	// A running job keeps its slot while the jobs it enqueues grow the
	// array and nested runs drain and compact it, and the mark sees it.
	// model is the FIFO order the queue must follow.
	var model []Id
	push := func(id Id) {
		q.Push(Job{Reaction: Reaction{Target: id}})
		model = append(model, id)
	}
	push(100)
	model = model[1:]
	outer := take(func() {
		for i := range 40 {
			push(Id(200 + i))
			if i%3 == 0 {
				want := model[0]
				model = model[1:]
				if got := take(func() { push(Id(300 + i)) }); got != want {
					t.Fatalf("nested take: got %d, want %d", got, want)
				}
			}
			if len(q.pins) != 1 || q.buf[q.pins[0]].Reaction.Target != 100 {
				t.Fatalf("pins %v lost the running job", q.pins)
			}
		}
	})
	if outer != 100 || len(q.pins) != 0 {
		t.Fatalf("outer = %d, pins %v", outer, q.pins)
	}
	for q.Len() > 0 {
		if got := take(nil); got != model[0] {
			t.Fatalf("drain: got %d, want %d", got, model[0])
		}
		model = model[1:]
	}
	for i, job := range q.buf[:cap(q.buf)] {
		if job != (Job{}) {
			t.Fatalf("slot %d kept job %d after the drain", i, job.Reaction.Target)
		}
	}

	// A job that enqueues the next one, as an await does, keeps reusing
	// the same slots and never allocates.
	size := len(q.buf)
	q.Push(Job{Reaction: Reaction{Target: 1}})
	allocs := testing.AllocsPerRun(1000, func() {
		q.Take()
		q.Push(Job{Reaction: Reaction{Target: 1}})
		q.Release()
	})
	if allocs != 0 || len(q.buf) != size {
		t.Fatalf("a chain of jobs allocates %.1f times and grows the ring to %d", allocs, len(q.buf))
	}
}
