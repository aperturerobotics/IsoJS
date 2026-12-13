package vmcore

import (
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// mustState fails unless promise p is in state kind, and returns its value.
func mustState(t *testing.T, vm *VM, p value.Id, kind object.PromiseStateKind) value.Value {
	t.Helper()
	got, v := state(vm, p)
	if got != kind {
		t.Fatalf("promise state %d, want %d (value %v)", got, kind, v)
	}
	return v
}

// drain runs every queued job, failing if one throws.
func drain(t *testing.T, vm *VM) {
	t.Helper()
	if r := vm.DrainJobs(); r.Threw {
		t.Fatalf("job threw %s", valueErrText(vm, r.Value))
	}
}

// iterFields returns an iterator result's value and done.
func iterFields(vm *VM, v value.Value) (value.Value, bool) {
	return vm.GetObj(v.Obj, vm.Names.Value), vm.GetObj(v.Obj, vm.Names.Done) == value.BoolVal(true)
}

// throwing is a program function that throws e.
func throwing(vm *VM, e value.Value) value.Value {
	return fn(vm, "throws", func(_ *VM, _ value.Value, _ []value.Value, _ value.Id) Result {
		return ErrResult(e)
	})
}

// newAsyncGen makes an async generator object in phase.
func newAsyncGen(vm *VM, phase object.AsyncPhase) (value.Id, *object.AsyncGen) {
	a := &object.AsyncGen{Phase: phase}
	return vm.Alloc(object.NewObj(idPtr(vm.Realm.AsyncGenProto), &object.KindAsyncGenerator{Gen: a})), a
}

// genMethod returns AsyncGenerator.prototype's method name.
func genMethod(t *testing.T, vm *VM, name string) value.Value {
	t.Helper()
	v, ok := vm.Heap[vm.Realm.AsyncGenProto].Props.Get(vm.Strings.Intern(name))
	if !ok {
		t.Fatalf("no %s method", name)
	}
	return v
}

// ---------------------------------------------------------------------------
// Promises
// ---------------------------------------------------------------------------

func TestReactionConstructors(t *testing.T) {
	f := value.NumVal(1)
	if r := ThenReaction(f, value.Undef(), 3); r.Kind != ReactionThen || r.OnFulfilled != f || r.Target != 3 {
		t.Errorf("then %+v", r)
	}
	if r := ResolveReaction(4); r.Kind != ReactionResolve || r.Target != 4 {
		t.Errorf("resolve %+v", r)
	}
	if r := CrossReaction(5); r.Kind != ReactionCross || r.Target != 5 {
		t.Errorf("cross %+v", r)
	}
	if r := FinallyReaction(f, 6); r.Kind != ReactionFinally || r.Cleanup != f || r.Target != 6 {
		t.Errorf("finally %+v", r)
	}
	if r := CombReaction(7, 2); r.Kind != ReactionComb || r.Comb != 7 || r.Index != 2 {
		t.Errorf("comb %+v", r)
	}
}

func TestSnapshotNatives(t *testing.T) {
	n := SnapshotNatives()
	if n[0].Name != "resolver_resolve" || n[1].Name != "resolver_reject" || n[0].Fn == nil || n[1].Fn == nil {
		t.Errorf("natives %+v", n)
	}
}

func TestNewPromiseAndAsPromise(t *testing.T) {
	vm := NewVM()
	p := vm.NewPromise()
	if !vm.IsPending(p) {
		t.Error("new promise not pending")
	}
	if id, ok := vm.AsPromise(value.ObjVal(p)); !ok || id != p {
		t.Error("AsPromise of a promise")
	}
	for _, v := range []value.Value{num(1), newObj(vm), value.ObjVal(NoObject)} {
		if _, ok := vm.AsPromise(v); ok {
			t.Errorf("AsPromise(%v)", v)
		}
	}
	if vm.IsPending(newObj(vm).Obj) || vm.IsPending(NoObject) {
		t.Error("IsPending of a non-promise")
	}
	// A promise without state is made one, pending.
	bare := vm.Alloc(object.NewObj(idPtr(vm.Realm.PromiseProto), &object.KindPromise{}))
	if !vm.IsPending(bare) || vm.Heap[bare].Kind.(*object.KindPromise).Data == nil {
		t.Error("bare promise")
	}
}

func TestSettle(t *testing.T) {
	vm := NewVM()
	p := vm.NewPromise()
	vm.Fulfill(p, num(1))
	vm.Reject(p, num(2)) // Settled promises are left alone.
	if v := mustState(t, vm, p, object.PromiseFulfilled); v != num(1) {
		t.Errorf("value %v", v)
	}
	// Settling a non-promise does nothing.
	vm.Fulfill(newObj(vm).Obj, num(1))

	// A rejection nobody reacts to is unhandled until a reaction comes.
	q := vm.NewPromise()
	vm.Reject(q, num(3))
	if len(vm.UnhandledRejections) != 1 || vm.UnhandledRejections[0] != q {
		t.Fatalf("unhandled %v", vm.UnhandledRejections)
	}
	derived := vm.NewPromise()
	vm.PerformThen(q, ResolveReaction(derived))
	if len(vm.UnhandledRejections) != 0 {
		t.Error("still unhandled")
	}
	drain(t, vm)
	if v := mustState(t, vm, derived, object.PromiseRejected); v != num(3) {
		t.Errorf("derived %v", v)
	}
	// derived rejected with no reaction, so it is unhandled in turn.
	if len(vm.UnhandledRejections) != 1 || vm.UnhandledRejections[0] != derived {
		t.Errorf("derived unhandled %v", vm.UnhandledRejections)
	}
	vm.UnhandledRejections = nil
	// A rejection with a reaction already is never unhandled; its reactions
	// run in order.
	r := vm.NewPromise()
	d1, d2 := vm.NewPromise(), vm.NewPromise()
	vm.PerformThen(r, ResolveReaction(d1))
	vm.PerformThen(r, ResolveReaction(d2))
	vm.Reject(r, num(4))
	if len(vm.UnhandledRejections) != 0 || len(vm.Jobs) != 2 {
		t.Errorf("unhandled %v jobs %d", vm.UnhandledRejections, len(vm.Jobs))
	}
	drain(t, vm)
	mustState(t, vm, d1, object.PromiseRejected)
	mustState(t, vm, d2, object.PromiseRejected)
	// A reaction on a non-promise is dropped.
	vm.PerformThen(newObj(vm).Obj, ResolveReaction(d1))
	if len(vm.Jobs) != 0 {
		t.Error("reaction on a non-promise queued")
	}
	// A reaction on a fulfilled promise is queued at once.
	vm.PerformThen(p, ResolveReaction(vm.NewPromise()))
	if len(vm.Jobs) != 1 || vm.Jobs[0].Outcome.Value != num(1) {
		t.Errorf("jobs %+v", vm.Jobs)
	}
}

func TestResolvePromise(t *testing.T) {
	vm := NewVM()
	// Plain values fulfill.
	p := vm.NewPromise()
	vm.ResolvePromise(p, num(1))
	mustState(t, vm, p, object.PromiseFulfilled)
	vm.ResolvePromise(p, num(2)) // Already settled.
	if _, v := state(vm, p); v != num(1) {
		t.Error("resettled")
	}
	// Itself rejects with a TypeError.
	self := vm.NewPromise()
	vm.ResolvePromise(self, value.ObjVal(self))
	if got := valueErrText(vm, mustState(t, vm, self, object.PromiseRejected)); got != "TypeError: "+chainingCycleMessage {
		t.Errorf("cycle %q", got)
	}
	// An object without a callable then fulfills.
	o := newObj(vm, kv{"then", num(1)})
	q := vm.NewPromise()
	vm.ResolvePromise(q, o)
	if v := mustState(t, vm, q, object.PromiseFulfilled); v != o {
		t.Errorf("non-thenable %v", v)
	}
	// A namespace is never a thenable.
	ns := value.ObjVal(vm.Alloc(object.NewObj(nil, &object.KindNamespace{Path: object.NsPath{Parent: object.NsPathRoot}})))
	r := vm.NewPromise()
	vm.ResolvePromise(r, ns)
	mustState(t, vm, r, object.PromiseFulfilled)

	// A callable then is adopted in a job.
	c := &counter{ret: OkResult(value.Undef())}
	thenable := newObj(vm, kv{"then", c.fn(vm)})
	s := vm.NewPromise()
	vm.ResolvePromise(s, thenable)
	if len(vm.Jobs) != 1 || vm.Jobs[0].Kind != JobThenable || vm.Jobs[0].Then.Kind != value.KindObj {
		t.Fatalf("jobs %+v", vm.Jobs)
	}
	drain(t, vm)
	if len(c.args) != 1 || len(c.args[0]) != 2 || c.this[0] != thenable {
		t.Fatalf("then call %v %v", c.this, c.args)
	}
	// The resolvers it got settle s, once.
	if r := vm.Call(c.args[0][0], []value.Value{num(7)}); r.Threw {
		t.Fatal("resolve threw")
	}
	vm.Call(c.args[0][1], []value.Value{num(8)})
	if v := mustState(t, vm, s, object.PromiseFulfilled); v != num(7) {
		t.Errorf("adopted %v", v)
	}

	// A program getter for then is left for the job to call.
	tg := newObj(vm)
	vm.DefineAccessorHalf(tg.Obj, vm.Names.Then, false, constFn(vm, num(1)), true)
	u := vm.NewPromise()
	vm.ResolvePromise(u, tg)
	if len(vm.Jobs) != 1 || vm.Jobs[0].Then.Kind != value.KindUndef {
		t.Fatalf("getter jobs %+v", vm.Jobs)
	}
	if vm.Reads.HasFault {
		t.Error("ResolvePromise faulted on the getter")
	}
	drain(t, vm)
	// The getter gave a non-callable then: the thenable itself fulfills.
	if v := mustState(t, vm, u, object.PromiseFulfilled); v != tg {
		t.Errorf("getter thenable %v", v)
	}
}

func TestThenableGetter(t *testing.T) {
	vm := NewVM()
	// The getter gives a callable then, which is called with the resolvers.
	c := &counter{ret: OkResult(value.Undef())}
	then := c.fn(vm)
	tg := newObj(vm)
	vm.DefineAccessorHalf(tg.Obj, vm.Names.Then, false, constFn(vm, then), true)
	p := vm.NewPromise()
	vm.ResolvePromise(p, tg)
	drain(t, vm)
	if len(c.args) != 1 || c.this[0] != tg {
		t.Fatalf("then calls %v", c.args)
	}
	vm.Call(c.args[0][1], []value.Value{num(5)})
	if v := mustState(t, vm, p, object.PromiseRejected); v != num(5) {
		t.Errorf("rejected %v", v)
	}

	// A getter that throws rejects the promise.
	bad := newObj(vm)
	vm.DefineAccessorHalf(bad.Obj, vm.Names.Then, false, throwing(vm, num(6)), true)
	q := vm.NewPromise()
	vm.ResolvePromise(q, bad)
	drain(t, vm)
	if v := mustState(t, vm, q, object.PromiseRejected); v != num(6) {
		t.Errorf("getter threw %v", v)
	}

	// A then that throws after resolving leaves the promise as it was.
	late := newObj(vm, kv{"then", fn(vm, "then", func(vm *VM, _ value.Value, args []value.Value, _ value.Id) Result {
		vm.Call(args[0], []value.Value{num(1)})
		return ErrResult(num(2))
	})})
	r := vm.NewPromise()
	vm.ResolvePromise(r, late)
	drain(t, vm)
	if v := mustState(t, vm, r, object.PromiseFulfilled); v != num(1) {
		t.Errorf("late throw %v", v)
	}
	// A then that throws first rejects it.
	early := newObj(vm, kv{"then", throwing(vm, num(3))})
	s := vm.NewPromise()
	vm.ResolvePromise(s, early)
	drain(t, vm)
	if v := mustState(t, vm, s, object.PromiseRejected); v != num(3) {
		t.Errorf("early throw %v", v)
	}
}

func TestThenableJobPromiseFastPath(t *testing.T) {
	vm := NewVM()
	inner := vm.NewPromise()
	outer := vm.NewPromise()
	vm.ResolvePromise(outer, value.ObjVal(inner))
	if len(vm.Jobs) != 1 || vm.Jobs[0].Then != value.ObjVal(vm.Realm.PromiseThen) {
		t.Fatalf("jobs %+v", vm.Jobs)
	}
	drain(t, vm)
	// The adoption is a reaction on inner, not a call of then.
	if d := vm.promiseData(inner); len(d.Reactions) != 1 {
		t.Fatalf("reactions %d", len(d.Reactions))
	}
	vm.Fulfill(inner, num(9))
	drain(t, vm)
	if v := mustState(t, vm, outer, object.PromiseFulfilled); v != num(9) {
		t.Errorf("adopted %v", v)
	}
	// Promise.prototype.then on a non-promise takes the generic path.
	target := vm.NewPromise()
	vm.EnqueueJob(Job{Kind: JobThenable, Promise: target, Thenable: newObj(vm), Then: value.ObjVal(vm.Realm.PromiseThen)})
	vm.DrainJobs()
	if vm.IsPending(target) {
		// then on an incompatible receiver throws, rejecting target.
		t.Error("generic path left target pending")
	}
}

func TestPromiseResolveAndAwait(t *testing.T) {
	vm := NewVM()
	p := vm.NewPromise()
	if vm.PromiseResolve(value.ObjVal(p)) != p {
		t.Error("promise passed through")
	}
	q := vm.PromiseResolve(num(1))
	if q == p || mustState(t, vm, q, object.PromiseFulfilled) != num(1) {
		t.Error("wrapped")
	}

	// Without a coroutine runner an await fails its job.
	vm.AwaitValue(num(2), 3)
	r := vm.DrainJobs()
	if got := threwText(t, vm, r); got != "Error: "+noCoroutineMessage {
		t.Errorf("no runner %q", got)
	}
	var resumed []uint32
	var outcomes []Result
	vm.ResumeCoroutine = func(_ *VM, c uint32, outcome Result) Result {
		resumed = append(resumed, c)
		outcomes = append(outcomes, outcome)
		return OkResult(value.Undef())
	}
	vm.AwaitValue(num(2), 3)
	vm.AwaitValue(rejected(vm, num(4)), 5)
	drain(t, vm)
	if len(resumed) != 2 || resumed[0] != 3 || outcomes[0].Value != num(2) || resumed[1] != 5 || !outcomes[1].Threw {
		t.Errorf("resumed %v %v", resumed, outcomes)
	}
}

func TestCreateResolvers(t *testing.T) {
	vm := NewVM()
	p := vm.NewPromise()
	res, rej := vm.CreateResolvers(p)
	if vm.functionName(res.Obj) != "" || vm.GetObj(res.Obj, vm.Names.Length) != num(1) {
		t.Error("resolver name or length")
	}
	vm.Call(rej, []value.Value{num(1)})
	vm.Call(res, []value.Value{num(2)})
	if v := mustState(t, vm, p, object.PromiseRejected); v != num(1) {
		t.Errorf("first call wins %v", v)
	}
	// Resolve with no argument fulfills with undefined.
	q := vm.NewPromise()
	res, _ = vm.CreateResolvers(q)
	vm.Call(res, nil)
	if v := mustState(t, vm, q, object.PromiseFulfilled); v.Kind != value.KindUndef {
		t.Errorf("no argument %v", v)
	}
	// takeResolver refuses anything but a resolver.
	if _, ok := vm.takeResolver(fn(vm, "f", nil).Obj); ok {
		t.Error("closure taken")
	}
	other := vm.NewNative(resolverResolve, num(1), 0, 1)
	if _, ok := vm.takeResolver(other); ok {
		t.Error("number data taken")
	}
	plain := vm.NewNative(resolverResolve, newObj(vm), 0, 1)
	if _, ok := vm.takeResolver(plain); ok {
		t.Error("object data taken")
	}
	far := vm.NewNative(resolverResolve, value.ObjVal(NoObject), 0, 1)
	if _, ok := vm.takeResolver(far); ok {
		t.Error("missing data taken")
	}
}

// ---------------------------------------------------------------------------
// Settle frames
// ---------------------------------------------------------------------------

func TestSettleThenAndTry(t *testing.T) {
	vm := NewVM()
	p := vm.NewPromise()
	c := &counter{ret: OkResult(num(3))}
	r := vm.EnterSettle(value.Undef(), SettleThen, value.ObjVal(p), value.Undef(), value.Undef(), c.fn(vm), num(9), []value.Value{num(1), num(2)})
	if r.Threw || r.Value.Kind != value.KindUndef {
		t.Fatalf("then %v", r)
	}
	if len(c.args) != 1 || len(c.args[0]) != 2 || c.this[0] != num(9) {
		t.Errorf("call %v %v", c.this, c.args)
	}
	mustState(t, vm, p, object.PromiseFulfilled)
	if len(vm.Stack) != 1 {
		t.Errorf("stack %v", vm.Stack)
	}
	vm.Stack = nil

	q := vm.NewPromise()
	r = vm.EnterSettle(value.Undef(), SettleTry, value.ObjVal(q), value.Undef(), value.Undef(), throwing(vm, num(4)), value.Undef(), nil)
	if r.Threw || r.Value != value.ObjVal(q) {
		t.Errorf("try %v", r)
	}
	if v := mustState(t, vm, q, object.PromiseRejected); v != num(4) {
		t.Errorf("try rejected %v", v)
	}
}

func TestSettleExecutor(t *testing.T) {
	vm := NewVM()
	p := vm.NewPromise()
	_, rej := vm.CreateResolvers(p)
	r := vm.EnterSettle(value.Undef(), SettleExecutor, value.ObjVal(p), rej, value.Undef(), throwing(vm, num(1)), value.Undef(), nil)
	if r.Threw || r.Value != value.ObjVal(p) {
		t.Fatalf("executor %v", r)
	}
	if v := mustState(t, vm, p, object.PromiseRejected); v != num(1) {
		t.Errorf("rejected %v", v)
	}
	// An executor that returns leaves the promise to its resolvers.
	q := vm.NewPromise()
	vm.Stack = nil
	r = vm.EnterSettle(value.Undef(), SettleExecutor, value.ObjVal(q), rej, value.Undef(), constFn(vm, num(1)), value.Undef(), nil)
	if r.Threw || !vm.IsPending(q) {
		t.Errorf("returned %v", r)
	}
	// A reject that throws throws from the frame.
	vm.Stack = nil
	r = vm.EnterSettle(value.Undef(), SettleExecutor, value.ObjVal(q), throwing(vm, num(2)), value.Undef(), throwing(vm, num(1)), value.Undef(), nil)
	if !r.Threw || r.Value != num(2) {
		t.Errorf("reject threw %v", r)
	}
}

func TestSettleFinally(t *testing.T) {
	vm := NewVM()
	// A cleanup that returns restores the fulfilled outcome.
	p := vm.NewPromise()
	vm.EnterSettle(value.Undef(), SettleFinally, value.ObjVal(p), num(finallyFulfilled), num(5), constFn(vm, num(0)), value.Undef(), nil)
	drain(t, vm)
	if v := mustState(t, vm, p, object.PromiseFulfilled); v != num(5) {
		t.Errorf("restored %v", v)
	}
	// It restores a rejection too.
	q := vm.NewPromise()
	vm.EnterSettle(value.Undef(), SettleFinally, value.ObjVal(q), num(finallyRejected), num(6), constFn(vm, num(0)), value.Undef(), nil)
	drain(t, vm)
	if v := mustState(t, vm, q, object.PromiseRejected); v != num(6) {
		t.Errorf("restored rejection %v", v)
	}
	// A cleanup that throws rejects with its reason.
	r := vm.NewPromise()
	vm.EnterSettle(value.Undef(), SettleFinally, value.ObjVal(r), num(finallyFulfilled), num(5), throwing(vm, num(7)), value.Undef(), nil)
	if v := mustState(t, vm, r, object.PromiseRejected); v != num(7) {
		t.Errorf("cleanup threw %v", v)
	}
	// A cleanup whose promise rejects rejects with that reason.
	s := vm.NewPromise()
	vm.EnterSettle(value.Undef(), SettleFinally, value.ObjVal(s), num(finallyFulfilled), num(5), constFn(vm, rejected(vm, num(8))), value.Undef(), nil)
	drain(t, vm)
	if v := mustState(t, vm, s, object.PromiseRejected); v != num(8) {
		t.Errorf("cleanup rejected %v", v)
	}
	vm.Stack = nil
}

func TestSettleSessionGet(t *testing.T) {
	vm := NewVM()
	name := str(vm, "run")
	// A getter giving a function calls it with the arguments, as a try.
	c := &counter{ret: OkResult(num(3))}
	p := vm.NewPromise()
	r := vm.EnterSettle(value.Undef(), SettleSessionGet, value.ObjVal(p), name, value.Undef(), constFn(vm, c.fn(vm)), num(9), []value.Value{num(1)})
	if r.Threw || r.Value != value.ObjVal(p) {
		t.Fatalf("session %v", r)
	}
	if len(c.args) != 1 || len(c.args[0]) != 1 || c.args[0][0] != num(1) || c.this[0] != num(9) {
		t.Errorf("call %v %v", c.this, c.args)
	}
	if v := mustState(t, vm, p, object.PromiseFulfilled); v != num(3) {
		t.Errorf("fulfilled %v", v)
	}
	// A getter giving something else rejects, naming the function.
	q := vm.NewPromise()
	vm.EnterSettle(value.Undef(), SettleSessionGet, value.ObjVal(q), name, value.Undef(), constFn(vm, num(1)), value.Undef(), nil)
	if got := valueErrText(vm, mustState(t, vm, q, object.PromiseRejected)); got != "TypeError: The session has no function run." {
		t.Errorf("not callable %q", got)
	}
	// Without a name the message leaves it out.
	q2 := vm.NewPromise()
	vm.EnterSettle(value.Undef(), SettleSessionGet, value.ObjVal(q2), value.Undef(), value.Undef(), constFn(vm, num(1)), value.Undef(), nil)
	if got := valueErrText(vm, mustState(t, vm, q2, object.PromiseRejected)); got != "TypeError: The session has no function ." {
		t.Errorf("no name %q", got)
	}
	// A target that is no object is left alone.
	vm.EnterSettle(value.Undef(), SettleSessionGet, value.Undef(), name, value.Undef(), constFn(vm, num(1)), value.Undef(), nil)
	// A getter that throws rejects.
	s := vm.NewPromise()
	vm.EnterSettle(value.Undef(), SettleSessionGet, value.ObjVal(s), name, value.Undef(), throwing(vm, num(4)), value.Undef(), nil)
	if v := mustState(t, vm, s, object.PromiseRejected); v != num(4) {
		t.Errorf("getter threw %v", v)
	}
	vm.Stack = nil
}

func TestSettleStepFinished(t *testing.T) {
	vm := NewVM()
	for i := 0; i <= settleSlotArgc; i++ {
		vm.push(num(0))
	}
	fr := Frame{Op: NativeOpSettle, base: 0, size: settleSlotArgc + 1}
	if s, err := SettleStep(vm, fr, FinishedInput(value.Undef())); err != nil || s.Kind != StepDone || s.Value.Kind != value.KindUndef {
		t.Errorf("finished %+v %v", s, err)
	}
	// settleThenGot on a resolver that is no object does nothing.
	vm.Stack[settleSlotThis] = value.Pack(num(1))
	if s, err := vm.settleThenGot(fr, num(1), num(2)); err != nil || s.Kind != StepDone {
		t.Errorf("then got %+v %v", s, err)
	}
}

// ---------------------------------------------------------------------------
// Jobs and reactions
// ---------------------------------------------------------------------------

func TestRunJobCall(t *testing.T) {
	vm := NewVM()
	c := &counter{ret: OkResult(num(2))}
	r := vm.RunJob(Job{Kind: JobCall, Callee: c.fn(vm), This: num(1), Args: []value.Value{num(3)}})
	if r.Value != num(2) || c.this[0] != num(1) || c.args[0][0] != num(3) {
		t.Errorf("call %v %v %v", r, c.this, c.args)
	}
}

func TestReactionThen(t *testing.T) {
	vm := NewVM()
	c := &counter{ret: OkResult(num(10))}
	d := vm.NewPromise()
	vm.PerformThen(vm.PromiseResolve(num(1)), ThenReaction(c.fn(vm), value.Undef(), d))
	drain(t, vm)
	if v := mustState(t, vm, d, object.PromiseFulfilled); v != num(10) || c.args[0][0] != num(1) {
		t.Errorf("fulfilled %v %v", v, c.args)
	}
	// A handler that is not callable passes the outcome on.
	e := vm.NewPromise()
	vm.PerformThen(vm.PromiseResolve(rejected(vm, num(2))), ThenReaction(c.fn(vm), num(0), e))
	drain(t, vm)
	if v := mustState(t, vm, e, object.PromiseRejected); v != num(2) {
		t.Errorf("passed %v", v)
	}
	// A handler that throws rejects.
	f := vm.NewPromise()
	vm.PerformThen(vm.PromiseResolve(rejected(vm, num(2))), ThenReaction(value.Undef(), throwing(vm, num(3)), f))
	drain(t, vm)
	if v := mustState(t, vm, f, object.PromiseRejected); v != num(3) {
		t.Errorf("handler threw %v", v)
	}
	if len(vm.Stack) != 0 {
		t.Errorf("stack %v", vm.Stack)
	}
}

func TestReactionFinally(t *testing.T) {
	vm := NewVM()
	c := &counter{ret: OkResult(num(0))}
	d := vm.NewPromise()
	vm.PerformThen(vm.PromiseResolve(rejected(vm, num(1))), FinallyReaction(c.fn(vm), d))
	drain(t, vm)
	if v := mustState(t, vm, d, object.PromiseRejected); v != num(1) || len(c.args) != 1 || len(c.args[0]) != 0 {
		t.Errorf("finally %v %v", v, c.args)
	}
	e := vm.NewPromise()
	vm.PerformThen(vm.PromiseResolve(num(2)), FinallyReaction(c.fn(vm), e))
	drain(t, vm)
	if v := mustState(t, vm, e, object.PromiseFulfilled); v != num(2) {
		t.Errorf("finally fulfilled %v", v)
	}
}

func TestReactionRestore(t *testing.T) {
	vm := NewVM()
	p := vm.NewPromise()
	vm.RunJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionRestore, Target: p, Restored: ErrResult(num(1))}, Outcome: OkResult(num(0))})
	if v := mustState(t, vm, p, object.PromiseRejected); v != num(1) {
		t.Errorf("restored %v", v)
	}
	q := vm.NewPromise()
	vm.RunJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionRestore, Target: q, Restored: OkResult(num(1))}, Outcome: ErrResult(num(2))})
	if v := mustState(t, vm, q, object.PromiseRejected); v != num(2) {
		t.Errorf("cleanup rejected %v", v)
	}
}

func TestReactionAwaitGen(t *testing.T) {
	vm := NewVM()
	g, _ := newAsyncGen(vm, object.AsyncPhaseExecuting)
	job := Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionAwaitGen, Gen: g}, Outcome: OkResult(num(1))}
	if got := threwText(t, vm, vm.RunJob(job)); got != "Error: "+noAsyncGenMessage {
		t.Errorf("no runner %q", got)
	}
	var seen []bool
	vm.RunAsyncGenerator = func(_ *VM, id value.Id, kind uint8, outcome Result, resumed bool) Result {
		if id != g || kind != ReqNext || outcome.Value != num(1) {
			t.Errorf("run %d %d %v", id, kind, outcome)
		}
		seen = append(seen, resumed)
		return OkResult(value.Undef())
	}
	vm.RunJob(job)
	if len(seen) != 1 || !seen[0] {
		t.Errorf("resumed %v", seen)
	}
}

func TestReactionFromSync(t *testing.T) {
	vm := NewVM()
	p := vm.NewPromise()
	vm.RunJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionFromSync, Target: p, Done: true}, Outcome: OkResult(num(1))})
	v, done := iterFields(vm, mustState(t, vm, p, object.PromiseFulfilled))
	if v != num(1) || !done {
		t.Errorf("result %v %v", v, done)
	}
	// A rejection closes the sync iterator first.
	c := &counter{ret: ErrResult(num(9))}
	sync := newObj(vm, kv{"return", c.fn(vm)})
	q := vm.NewPromise()
	vm.RunJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionFromSync, Target: q, Close: Some(sync.Obj)}, Outcome: ErrResult(num(2))})
	if v := mustState(t, vm, q, object.PromiseRejected); v != num(2) || len(c.this) != 1 || c.this[0] != sync {
		t.Errorf("closed %v %v", v, c.this)
	}
	// Without a return method there is nothing to close.
	r := vm.NewPromise()
	vm.RunJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionFromSync, Target: r, Close: Some(newObj(vm).Obj)}, Outcome: ErrResult(num(3))})
	mustState(t, vm, r, object.PromiseRejected)
	// A return getter that throws is ignored.
	bad := newObj(vm)
	vm.DefineAccessorHalf(bad.Obj, vm.Names.Return, false, throwing(vm, num(4)), true)
	s := vm.NewPromise()
	vm.RunJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionFromSync, Target: s, Close: Some(bad.Obj)}, Outcome: ErrResult(num(5))})
	if v := mustState(t, vm, s, object.PromiseRejected); v != num(5) {
		t.Errorf("getter threw %v", v)
	}
}

func TestReactionProgram(t *testing.T) {
	vm := NewVM()
	for _, o := range []Result{OkResult(num(1)), ErrResult(num(2))} {
		vm.RunJob(Job{Kind: JobReaction, Reaction: Reaction{Kind: ReactionProgram}, Outcome: o})
	}
	if !vm.ProgramOutcome.Ok || vm.ProgramOutcome.Val.Threw || vm.ProgramOutcome.Val.Value != num(1) {
		t.Errorf("outcome %+v", vm.ProgramOutcome)
	}
}

func TestIterResult(t *testing.T) {
	vm := NewVM()
	r := vm.IterResult(num(1), false)
	if keyTexts(vm, vm.OwnPropertyKeys(r.Obj)) != "value,done" {
		t.Error("keys")
	}
	if v, done := iterFields(vm, r); v != num(1) || done {
		t.Errorf("fields %v %v", v, done)
	}
}

// ---------------------------------------------------------------------------
// Combinators
// ---------------------------------------------------------------------------

// newComb makes a combinator of kind over n elements.
func newComb(vm *VM, kind object.CombKind, n int) (comb, p value.Id) {
	p = vm.NewPromise()
	comb = vm.Alloc(object.NewObj(nil, &object.KindCombinator{Combinator: &object.Combinator{
		Kind: kind, Promise: p, Values: make([]value.Value, n), Remaining: n,
	}}))
	return comb, p
}

// combine runs a combinator reaction for element index.
func combine(vm *VM, comb value.Id, index int, outcome Result) {
	vm.RunJob(Job{Kind: JobReaction, Reaction: CombReaction(comb, index), Outcome: outcome})
}

func TestCombinatorAll(t *testing.T) {
	vm := NewVM()
	comb, p := newComb(vm, object.CombAll, 2)
	combine(vm, comb, 1, OkResult(num(2)))
	if !vm.IsPending(p) {
		t.Fatal("settled early")
	}
	combine(vm, comb, 0, OkResult(num(1)))
	arr := mustState(t, vm, p, object.PromiseFulfilled)
	items := vm.Heap[arr.Obj].Kind.(*object.KindArray).Items
	if len(items) != 2 || items[0] != num(1) || items[1] != num(2) {
		t.Errorf("values %v", items)
	}
	// One rejection rejects.
	comb, p = newComb(vm, object.CombAll, 2)
	combine(vm, comb, 0, ErrResult(num(3)))
	if v := mustState(t, vm, p, object.PromiseRejected); v != num(3) {
		t.Errorf("rejected %v", v)
	}
	// A reaction for something not a combinator is dropped.
	combine(vm, newObj(vm).Obj, 0, OkResult(num(1)))
	empty := vm.Alloc(object.NewObj(nil, &object.KindCombinator{}))
	combine(vm, empty, 0, OkResult(num(1)))
}

func TestCombinatorAllSettled(t *testing.T) {
	vm := NewVM()
	comb, p := newComb(vm, object.CombAllSettled, 2)
	combine(vm, comb, 0, ErrResult(num(1)))
	combine(vm, comb, 1, OkResult(num(2)))
	arr := mustState(t, vm, p, object.PromiseFulfilled)
	items := vm.Heap[arr.Obj].Kind.(*object.KindArray).Items
	if textOf(vm, vm.GetObj(items[0].Obj, vm.Names.Status)) != "rejected" || vm.GetObj(items[0].Obj, vm.Names.Reason) != num(1) {
		t.Error("rejected record")
	}
	if textOf(vm, vm.GetObj(items[1].Obj, vm.Names.Status)) != "fulfilled" || vm.GetObj(items[1].Obj, vm.Names.Value) != num(2) {
		t.Error("fulfilled record")
	}
	if !vm.Heap[items[0].Obj].Contained {
		t.Error("record not contained")
	}
}

func TestCombinatorAny(t *testing.T) {
	vm := NewVM()
	comb, p := newComb(vm, object.CombAny, 2)
	combine(vm, comb, 0, ErrResult(num(1)))
	combine(vm, comb, 1, OkResult(num(2)))
	if v := mustState(t, vm, p, object.PromiseFulfilled); v != num(2) {
		t.Errorf("any %v", v)
	}
	comb, p = newComb(vm, object.CombAny, 2)
	combine(vm, comb, 1, ErrResult(num(2)))
	combine(vm, comb, 0, ErrResult(num(1)))
	e := mustState(t, vm, p, object.PromiseRejected)
	if got := valueErrText(vm, e); got != "AggregateError: "+allRejectedMessage {
		t.Errorf("aggregate %q", got)
	}
	errs, ok := vm.Heap[e.Obj].Props.Get(vm.Strings.Intern("errors"))
	if !ok {
		t.Fatal("no errors")
	}
	items := vm.Heap[errs.Obj].Kind.(*object.KindArray).Items
	if len(items) != 2 || items[0] != num(1) || items[1] != num(2) {
		t.Errorf("errors %v", items)
	}
}

// ---------------------------------------------------------------------------
// Async generators
// ---------------------------------------------------------------------------

func TestSetupAsyncIteration(t *testing.T) {
	vm := NewVM()
	gfp, gp := vm.NewObject(), vm.NewObject()
	vm.Realm.GeneratorFunctionProto, vm.Realm.GeneratorProto = gfp, gp
	vm.SetupAsyncIteration()
	r := vm.Realm
	self, ok := vm.Heap[r.AsyncIterProto].Props.Get(object.SymAsyncIterator)
	if !ok {
		t.Fatal("no Symbol.asyncIterator")
	}
	o := newObj(vm)
	if res := vm.CallWithThis(self, o, nil); res.Value != o {
		t.Errorf("self %v", res)
	}
	if r.AsyncGenFunctionProto == NoObject || r.AsyncFunctionProto == NoObject {
		t.Fatal("function prototypes missing")
	}
	if v, _ := vm.Heap[r.AsyncGenFunctionProto].Props.Get(vm.Names.Prototype); v != value.ObjVal(r.AsyncGenProto) {
		t.Error("async generator function prototype")
	}
	if v, _ := vm.Heap[r.AsyncGenProto].Props.Get(vm.Names.Constructor); v != value.ObjVal(r.AsyncGenFunctionProto) {
		t.Error("constructor")
	}
	if v, _ := vm.Heap[gfp].Props.Get(vm.Names.Prototype); v != value.ObjVal(gp) {
		t.Error("generator function prototype")
	}
	for _, name := range []string{"next", "return", "throw"} {
		m := genMethod(t, vm, name)
		if vm.functionName(m.Obj) != name || vm.GetObj(m.Obj, vm.Names.Length) != num(1) {
			t.Errorf("%s name or length", name)
		}
		p, _ := vm.Heap[r.AsyncGenProto].Props.Prop(vm.Strings.Intern(name))
		if p.Flags != object.FlagHidden {
			t.Errorf("%s flags %d", name, p.Flags)
		}
	}
	// Without generator prototypes, no link is made.
	vm2 := NewVM()
	vm2.SetupAsyncIteration()
}

func TestAsyncGenIncompatible(t *testing.T) {
	vm := NewVM()
	vm.SetupAsyncIteration()
	for _, name := range []string{"next", "return", "throw"} {
		for _, this := range []value.Value{num(1), newObj(vm), value.ObjVal(NoObject)} {
			r := vm.CallWithThis(genMethod(t, vm, name), this, nil)
			p, _ := vm.AsPromise(r.Value)
			want := "TypeError: AsyncGenerator.prototype." + name + " called on incompatible receiver."
			if got := valueErrText(vm, mustState(t, vm, p, object.PromiseRejected)); got != want {
				t.Errorf("%s: %q", name, got)
			}
		}
	}
	// An async generator object without state is incompatible too.
	empty := vm.Alloc(object.NewObj(nil, &object.KindAsyncGenerator{}))
	if vm.asyncGen(empty) != nil {
		t.Error("state of an empty generator")
	}
}

func TestAsyncGenNext(t *testing.T) {
	vm := NewVM()
	vm.SetupAsyncIteration()
	g, a := newAsyncGen(vm, object.AsyncPhaseStart)
	next := genMethod(t, vm, "next")

	// Without a runner the request fails, the generator left executing.
	r := vm.CallWithThis(next, value.ObjVal(g), []value.Value{num(1)})
	if !r.Threw || !strings.Contains(valueErrText(vm, r.Value), noAsyncGenMessage) || a.Phase != object.AsyncPhaseExecuting {
		t.Fatalf("no runner %v phase %d", r, a.Phase)
	}
	a.Phase, a.Queue = object.AsyncPhaseStart, nil

	type run struct {
		kind    uint8
		outcome Result
	}
	var runs []run
	vm.RunAsyncGenerator = func(_ *VM, _ value.Id, kind uint8, outcome Result, _ bool) Result {
		runs = append(runs, run{kind, outcome})
		return OkResult(value.Undef())
	}
	r = vm.CallWithThis(next, value.ObjVal(g), []value.Value{num(1)})
	p1, _ := vm.AsPromise(r.Value)
	if len(runs) != 1 || runs[0].kind != ReqNext || runs[0].outcome.Value != num(1) || a.Phase != object.AsyncPhaseExecuting || len(a.Queue) != 1 {
		t.Fatalf("started %+v phase %d", runs, a.Phase)
	}
	// While executing a request only queues.
	r = vm.CallWithThis(next, value.ObjVal(g), []value.Value{num(2)})
	p2, _ := vm.AsPromise(r.Value)
	if len(runs) != 1 || len(a.Queue) != 2 {
		t.Fatalf("queued %+v %d", runs, len(a.Queue))
	}
	// The body yields: the first request is answered and the next goes on.
	kind, v, ok := vm.AsyncGeneratorYielded(g, num(10))
	if !ok || kind != ReqNext || v != num(2) {
		t.Errorf("yielded %d %v %v", kind, v, ok)
	}
	if v, done := iterFields(vm, mustState(t, vm, p1, object.PromiseFulfilled)); v != num(10) || done {
		t.Errorf("p1 %v %v", v, done)
	}
	// It yields again with nothing waiting, suspending at the yield.
	if _, _, ok := vm.AsyncGeneratorYielded(g, num(11)); ok || a.Phase != object.AsyncPhaseYield {
		t.Errorf("suspended %v %d", ok, a.Phase)
	}
	mustState(t, vm, p2, object.PromiseFulfilled)
	// A request at a yield runs the body again.
	vm.CallWithThis(next, value.ObjVal(g), nil)
	if len(runs) != 2 || a.Phase != object.AsyncPhaseExecuting {
		t.Errorf("resumed %+v %d", runs, a.Phase)
	}
	// A runner that throws throws from the request.
	a.Phase, a.Queue = object.AsyncPhaseYield, nil
	vm.RunAsyncGenerator = func(*VM, value.Id, uint8, Result, bool) Result { return ErrResult(num(5)) }
	if r := vm.CallWithThis(next, value.ObjVal(g), nil); !r.Threw || r.Value != num(5) {
		t.Errorf("runner threw %v", r)
	}
	// Yielded on something that is not a generator answers nothing.
	if _, _, ok := vm.AsyncGeneratorYielded(newObj(vm).Obj, num(1)); ok {
		t.Error("yielded on an object")
	}
}

func TestAsyncGenCompleted(t *testing.T) {
	vm := NewVM()
	vm.SetupAsyncIteration()
	g, a := newAsyncGen(vm, object.AsyncPhaseCompleted)
	r := vm.CallWithThis(genMethod(t, vm, "next"), value.ObjVal(g), nil)
	p, _ := vm.AsPromise(r.Value)
	if v, done := iterFields(vm, mustState(t, vm, p, object.PromiseFulfilled)); v.Kind != value.KindUndef || !done {
		t.Errorf("next %v %v", v, done)
	}
	// throw on a completed generator rejects.
	r = vm.CallWithThis(genMethod(t, vm, "throw"), value.ObjVal(g), []value.Value{num(1)})
	p, _ = vm.AsPromise(r.Value)
	if v := mustState(t, vm, p, object.PromiseRejected); v != num(1) {
		t.Errorf("throw %v", v)
	}
	// return waits for its value, then answers done.
	r = vm.CallWithThis(genMethod(t, vm, "return"), value.ObjVal(g), []value.Value{fulfilled(vm, num(2))})
	p, _ = vm.AsPromise(r.Value)
	if a.Phase != object.AsyncPhaseAwaitingReturn || !vm.IsPending(p) {
		t.Fatalf("awaiting %d", a.Phase)
	}
	drain(t, vm)
	if v, done := iterFields(vm, mustState(t, vm, p, object.PromiseFulfilled)); v != num(2) || !done {
		t.Errorf("return %v %v", v, done)
	}
	if a.Phase != object.AsyncPhaseCompleted {
		t.Errorf("phase %d", a.Phase)
	}
}

func TestAsyncGenUnstarted(t *testing.T) {
	vm := NewVM()
	vm.SetupAsyncIteration()
	// throw on an unstarted generator completes it.
	g, a := newAsyncGen(vm, object.AsyncPhaseStart)
	r := vm.CallWithThis(genMethod(t, vm, "throw"), value.ObjVal(g), []value.Value{num(1)})
	p, _ := vm.AsPromise(r.Value)
	if mustState(t, vm, p, object.PromiseRejected) != num(1) || a.Phase != object.AsyncPhaseCompleted || a.State.Kind != object.GenDone {
		t.Errorf("throw phase %d state %d", a.Phase, a.State.Kind)
	}
	// return on an unstarted generator whose value rejects rejects.
	h, b := newAsyncGen(vm, object.AsyncPhaseStart)
	r = vm.CallWithThis(genMethod(t, vm, "return"), value.ObjVal(h), []value.Value{rejected(vm, num(3))})
	q, _ := vm.AsPromise(r.Value)
	if b.State.Kind != object.GenDone {
		t.Error("return did not end the generator")
	}
	drain(t, vm)
	if v := mustState(t, vm, q, object.PromiseRejected); v != num(3) {
		t.Errorf("return rejected %v", v)
	}
}

func TestAsyncGeneratorFinish(t *testing.T) {
	vm := NewVM()
	g, a := newAsyncGen(vm, object.AsyncPhaseExecuting)
	ps := make([]value.Id, 4)
	kinds := []uint8{ReqNext, ReqNext, ReqThrow, ReqReturn}
	for i := range ps {
		ps[i] = vm.NewPromise()
		a.Queue = append(a.Queue, object.AsyncRequest{Kind: kinds[i], Value: num(float64(i)), Promise: ps[i]})
	}
	// The body returned: the first request gets the value, the next an end,
	// the throw its reason, and the return waits for its value.
	vm.AsyncGeneratorFinish(g, OkResult(num(9)))
	if v, done := iterFields(vm, mustState(t, vm, ps[0], object.PromiseFulfilled)); v != num(9) || !done {
		t.Errorf("first %v %v", v, done)
	}
	if v, done := iterFields(vm, mustState(t, vm, ps[1], object.PromiseFulfilled)); v.Kind != value.KindUndef || !done {
		t.Errorf("second %v %v", v, done)
	}
	if v := mustState(t, vm, ps[2], object.PromiseRejected); v != num(2) {
		t.Errorf("throw %v", v)
	}
	if a.Phase != object.AsyncPhaseAwaitingReturn || !vm.IsPending(ps[3]) {
		t.Fatalf("return phase %d", a.Phase)
	}
	drain(t, vm)
	if v, done := iterFields(vm, mustState(t, vm, ps[3], object.PromiseFulfilled)); v != num(3) || !done {
		t.Errorf("return %v %v", v, done)
	}
	if a.Phase != object.AsyncPhaseCompleted || len(a.Queue) != 0 {
		t.Errorf("end phase %d queue %d", a.Phase, len(a.Queue))
	}

	// A body that threw rejects its request.
	h, b := newAsyncGen(vm, object.AsyncPhaseExecuting)
	q := vm.NewPromise()
	b.Queue = []object.AsyncRequest{{Kind: ReqNext, Promise: q}}
	vm.AsyncGeneratorFinish(h, ErrResult(num(4)))
	if v := mustState(t, vm, q, object.PromiseRejected); v != num(4) {
		t.Errorf("threw %v", v)
	}
	// Finishing something that is not a generator, or one with no request,
	// does nothing.
	vm.AsyncGeneratorFinish(newObj(vm).Obj, OkResult(num(1)))
	vm.AsyncGeneratorFinish(h, OkResult(num(1)))
	vm.awaitReturn(h)
	vm.awaitReturn(NoObject)
	if len(vm.Jobs) != 0 {
		t.Errorf("jobs %d", len(vm.Jobs))
	}
}
