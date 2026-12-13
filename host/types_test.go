package host

import (
	"errors"
	"math"
	"math/big"
	"strings"
	"testing"
)

func TestStringsTable(t *testing.T) {
	s := FreshStrings()
	a := s.Intern("foo")
	if a <= SymLast || s.Intern("foo") != a || s.AtomStr(a) != "foo" {
		t.Fatalf("Intern/AtomStr broken: %d", a)
	}
	if s.AtomStr(SymIterator) != "Symbol.iterator" || s.AtomStr(Atom(9999)) != "" {
		t.Fatalf("AtomStr of symbol or unknown atom")
	}
	id := s.Alloc("héllo")
	if s.Get(id) != "héllo" || s.ByteLen(id) != 6 || s.Len() != 2 || s.Alloc("") != 0 {
		t.Fatalf("Alloc/Get/ByteLen/Len broken")
	}
}

func TestValueHelpers(t *testing.T) {
	vm := NewVM(nil, DefaultLimits(), nil)
	if id, ok := ObjValue(3).AsObj(); !ok || id != 3 {
		t.Fatalf("AsObj")
	}
	if _, ok := NumValue(1).AsObj(); ok {
		t.Fatalf("AsObj on number")
	}
	if n, ok := NumValue(2.5).AsNum(); !ok || n != 2.5 {
		t.Fatalf("AsNum")
	}
	truthy := []Value{BoolValue(true), NumValue(-1), vm.NewString("x"), ObjValue(0), vm.NewBigInt(big.NewInt(3))}
	falsy := []Value{UndefValue(), NullValue(), BoolValue(false), NumValue(0), NumValue(math.NaN()),
		vm.NewString(""), vm.NewBigInt(big.NewInt(0)), UninitValue()}
	for _, v := range truthy {
		if !vm.IsTruthy(v) {
			t.Errorf("%v should be truthy", v)
		}
	}
	for _, v := range falsy {
		if vm.IsTruthy(v) {
			t.Errorf("%v should be falsy", v)
		}
	}
	if !SameValue(NumValue(math.NaN()), NumValue(math.NaN())) || SameValue(NumValue(0), NumValue(math.Copysign(0, -1))) {
		t.Fatalf("SameValue")
	}
}

func TestVMObjectsAndCalls(t *testing.T) {
	vm := NewVM(nil, DefaultLimits(), nil)
	x := vm.Atoms.Intern("x")
	obj := vm.NewObject()
	vm.DefineProp(obj, x, NumValue(1), PropDefault)
	arr := vm.NewArray([]Value{NumValue(1), vm.NewString("a")})
	vm.DefineProp(obj, vm.Atoms.Intern("list"), ObjValue(arr), PropDefault)
	if got := vm.FormatValue(ObjValue(obj)); got != "{ x: 1, list: [ 1, \"a\" ] }" {
		t.Fatalf("FormatValue = %s", got)
	}
	add := vm.NewNative("add", 2, func(vm *VM, _ Value, args []Value) (Value, error) {
		return NumValue(args[0].Num + args[1].Num), nil
	})
	if got := vm.FormatValue(ObjValue(add)); got != "[Function: add]" {
		t.Fatalf("FormatValue(fn) = %s", got)
	}
	got, err := vm.Call(ObjValue(add), UndefValue(), []Value{NumValue(2), NumValue(3)})
	if err != nil || got.Num != 5 {
		t.Fatalf("Call = %v, %v", got, err)
	}
	_, err = vm.Call(NumValue(1), UndefValue(), nil)
	var thrown *Thrown
	if !errors.As(err, &thrown) || vm.FormatValue(thrown.Value) != "TypeError: 1 is not a function" {
		t.Fatalf("calling a number: %v", err)
	}
	if FormatNumber(1e21) != "1e+21" || FormatNumber(1.5e-7) != "1.5e-7" || FormatNumber(123.25) != "123.25" {
		t.Fatalf("FormatNumber")
	}
	if len(vm.RootIDs()) == 0 {
		t.Fatalf("RootIDs empty")
	}
}

func TestVMPromises(t *testing.T) {
	vm := NewVM(nil, DefaultLimits(), nil)
	inner, outer := vm.NewPromise(), vm.NewPromise()
	var seen []Value
	vm.Subscribe(outer, Reaction{Kind: ReactionCallback, Callback: func(_ *VM, s PromiseState, v Value) error {
		if s != PromiseFulfilled {
			t.Errorf("state = %s", s)
		}
		seen = append(seen, v)
		return nil
	}})
	if err := vm.ResolvePromise(outer, ObjValue(inner)); err != nil {
		t.Fatal(err)
	}
	if err := vm.ResolvePromise(inner, NumValue(7)); err != nil {
		t.Fatal(err)
	}
	if err := vm.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0].Num != 7 {
		t.Fatalf("adopted value = %v", seen)
	}
	rejected := vm.NewPromise()
	_ = vm.RejectPromise(rejected, NumValue(1))
	if got := vm.FormatValue(ObjValue(rejected)); got != "Promise { <rejected> 1 }" {
		t.Fatalf("FormatValue(promise) = %s", got)
	}
	// Resolving a promise with itself rejects it.
	self := vm.NewPromise()
	_ = vm.ResolvePromise(self, ObjValue(self))
	if vm.GetObj(self).Promise.State != PromiseRejected {
		t.Fatalf("self-resolution should reject")
	}
}

func TestKindStrings(t *testing.T) {
	values := map[ValueKind]string{
		ValUndef: "undefined", ValNull: "null", ValBool: "boolean", ValNum: "number", ValStr: "string",
		ValObj: "object", ValSym: "symbol", ValBig: "bigint", ValUninit: "uninitialized", ValueKind(200): "unknown",
	}
	for k, want := range values {
		if k.String() != want {
			t.Errorf("ValueKind(%d) = %q", k, k.String())
		}
	}
	states := map[PromiseState]string{PromisePending: "pending", PromiseFulfilled: "fulfilled", PromiseRejected: "rejected", PromiseState(9): "pending"}
	for s, want := range states {
		if s.String() != want {
			t.Errorf("PromiseState(%d) = %q", s, s.String())
		}
	}
	diags := map[DiagnosticKind]string{
		DiagSyntaxError: "SyntaxError", DiagTypeError: "TypeError", DiagReferenceError: "ReferenceError",
		DiagRangeError: "RangeError", DiagUncaught: "Error", DiagTimeout: "Timeout", DiagOutputLimit: "OutputLimit",
		DiagHeapLimit: "HeapLimit", DiagStepLimit: "StepLimit", DiagHostError: "HostError", DiagInternal: "InternalError",
		DiagInterrupted: "Interrupted", DiagnosticKind(99): "InternalError",
	}
	for k, want := range diags {
		if k.String() != want {
			t.Errorf("DiagnosticKind(%d) = %q", k, k.String())
		}
	}
	sizes := map[TypedElem]int{
		ElemInt8: 1, ElemUint8: 1, ElemUint8Clamped: 1, ElemInt16: 2, ElemUint16: 2, ElemInt32: 4, ElemUint32: 4,
		ElemFloat32: 4, ElemFloat64: 8, ElemBigInt64: 8, ElemBigUint64: 8,
	}
	for e, want := range sizes {
		if e.Size() != want {
			t.Errorf("TypedElem(%d).Size() = %d", e, e.Size())
		}
	}
}

func TestErrorsAndSmallValues(t *testing.T) {
	if got := (&Diagnostic{Kind: DiagTypeError, Message: "x is not a function"}).Error(); got != "TypeError: x is not a function" {
		t.Fatalf("Diagnostic.Error: %q", got)
	}
	if got := (&Diagnostic{Kind: DiagTimeout, Message: "slow"}).Error(); got != "Timeout: slow" {
		t.Fatalf("Diagnostic.Error timeout: %q", got)
	}
	if got := (&Thrown{Value: NumValue(1)}).Error(); got != "uncaught exception" {
		t.Fatalf("Thrown.Error without trace: %q", got)
	}
	if got := (&Thrown{Trace: "Error: boom"}).Error(); got != "Error: boom" {
		t.Fatalf("Thrown.Error with trace: %q", got)
	}
	hs := NewHostString("héllo")
	if hs.Len() != 6 || hs.String() != "héllo" || NewHostString("").Len() != 0 {
		t.Fatal("HostString")
	}
	if (BigNum{}).String() != "0" || (BigNum{Int: big.NewInt(-12)}).String() != "-12" {
		t.Fatal("BigNum.String")
	}
	for v, want := range map[Value]bool{UndefValue(): true, NullValue(): true, NumValue(0): false, BoolValue(false): false, UninitValue(): false} {
		if v.IsNullish() != want {
			t.Errorf("IsNullish(%v) != %v", v, want)
		}
	}
	if _, ok := NumValue(1).AsStr(); ok {
		t.Fatal("AsStr on a number")
	}
	if id, ok := StrValue(3).AsStr(); !ok || id != 3 {
		t.Fatal("AsStr")
	}
	if _, ok := StrValue(3).AsNum(); ok {
		t.Fatal("AsNum on a string")
	}
	if FreshStrings().Get(StrID(99)) != "" {
		t.Fatal("unknown string id")
	}
}

func TestObjDeleteAndSetObj(t *testing.T) {
	vm := newTestVM()
	o := NewObj(KindOrdinary, NoID)
	a, b, c := vm.Atoms.Intern("a"), vm.Atoms.Intern("b"), vm.Atoms.Intern("c")
	o.Put(a, NumValue(1), PropDefault)
	o.Put(b, NumValue(2), PropDefault)
	o.Put(c, NumValue(3), PropDefault)
	if !o.Delete(b) || len(o.Props) != 2 || o.Props[0].Key != a || o.Props[1].Key != c {
		t.Fatalf("delete middle: %+v", o.Props)
	}
	if o.Delete(b) {
		t.Fatal("deleting a missing key")
	}
	if !o.Delete(c) || !o.Delete(a) || len(o.Props) != 0 {
		t.Fatalf("delete rest: %+v", o.Props)
	}

	id := vm.NewObject()
	vm.SetObj(id, NewObj(KindArray, NoID))
	if o := vm.GetObj(id); o.Kind != KindArray || o.Proto != NoID {
		t.Fatalf("SetObj: %+v", o)
	}
	n := len(vm.Heap)
	vm.SetObj(ID(1<<30), NewObj(KindArray, NoID))
	vm.SetObj(NoID, NewObj(KindArray, NoID))
	if len(vm.Heap) != n {
		t.Fatal("SetObj out of range changes nothing")
	}
}

func TestCallBoundAndClosures(t *testing.T) {
	vm := newTestVM()
	var gotThis Value
	var gotArgs []Value
	var gotCallee ID
	target := vm.NewNative("target", 0, func(vm *VM, this Value, args []Value) (Value, error) {
		gotThis, gotArgs, gotCallee = this, args, vm.CurrentCallee
		return NumValue(float64(len(args))), nil
	})
	bind := func(target ID, this Value, args ...Value) ID {
		o := NewObj(KindBound, vm.Realm.FunctionProto)
		o.Bound = &BoundFn{Target: target, This: this, Args: args}
		return vm.Alloc(o)
	}
	inner := bind(target, NumValue(1), vm.NewString("a"))
	outer := bind(inner, NumValue(2), vm.NewString("b"))
	got, err := vm.Call(ObjValue(outer), NumValue(9), []Value{vm.NewString("c")})
	if err != nil || got.Num != 3 {
		t.Fatalf("bound call: %v %v", got, err)
	}
	if gotThis.Num != 1 || len(gotArgs) != 3 || vm.Text(gotArgs[0]) != "a" || vm.Text(gotArgs[1]) != "b" || vm.Text(gotArgs[2]) != "c" {
		t.Fatalf("bound this/args: %v %v", gotThis, gotArgs)
	}
	if gotCallee != target || vm.CurrentCallee != NoID {
		t.Fatalf("CurrentCallee: during %d after %d", gotCallee, vm.CurrentCallee)
	}
	// The bound function's own arguments are not changed by calls.
	if len(vm.GetObj(inner).Bound.Args) != 1 {
		t.Fatal("bound args mutated")
	}

	// A bind cycle ends at the depth bound.
	self := bind(target, UndefValue())
	vm.GetObj(self).Bound.Target = self
	_, err = vm.Call(ObjValue(self), UndefValue(), nil)
	var th *Thrown
	if !errors.As(err, &th) || vm.FormatValue(th.Value) != "RangeError: Maximum call stack size exceeded" {
		t.Fatalf("bind cycle: %v", err)
	}
	// A bound function whose target is gone is not callable.
	dangling := bind(ID(1<<30), UndefValue())
	if _, err := vm.Call(ObjValue(dangling), UndefValue(), nil); !errors.As(err, &th) || vm.FormatValue(th.Value) != "TypeError: [object] is not a function" {
		t.Fatalf("dangling target: %v", err)
	}

	// Closures need an Invoke.
	cl := NewObj(KindFunction, vm.Realm.FunctionProto)
	cl.Closure = &Closure{Proto: &FuncProto{}}
	clID := vm.Alloc(cl)
	if _, err := vm.Call(ObjValue(clID), UndefValue(), nil); !errors.As(err, &th) || vm.FormatValue(th.Value) != "TypeError: bytecode functions cannot run in this VM" {
		t.Fatalf("closure without Invoke: %v", err)
	}
	vm.Invoke = func(vm *VM, callee ID, this Value, args []Value) (Value, error) {
		if callee != clID {
			t.Errorf("invoked %d", callee)
		}
		return NumValue(this.Num + float64(len(args))), nil
	}
	bc := bind(clID, NumValue(10), NumValue(0))
	if got, err := vm.Call(ObjValue(bc), UndefValue(), []Value{NumValue(0)}); err != nil || got.Num != 12 {
		t.Fatalf("bound closure: %v %v", got, err)
	}
}

// thenable returns an object whose then method is fn.
func thenable(vm *VM, fn NativeFunc) ID {
	id := vm.NewObject()
	vm.DefineProp(id, vm.Names.Then, ObjValue(vm.NewNative("then", 2, fn)), PropDefault)
	return id
}

func TestResolvePromiseThenables(t *testing.T) {
	settled := func(t *testing.T, vm *VM, p ID, state PromiseState) Value {
		t.Helper()
		if err := vm.RunJobs(); err != nil {
			t.Fatalf("RunJobs: %v", err)
		}
		pr := vm.GetObj(p).Promise
		if pr.State != state {
			t.Fatalf("state %s want %s", pr.State, state)
		}
		return pr.Result
	}

	t.Run("resolves", func(t *testing.T) {
		vm := newTestVM()
		var sawThis Value
		obj := thenable(vm, func(vm *VM, this Value, args []Value) (Value, error) {
			sawThis = this
			return vm.Call(args[0], UndefValue(), []Value{NumValue(5)})
		})
		p := vm.NewPromise()
		if err := vm.ResolvePromise(p, ObjValue(obj)); err != nil {
			t.Fatal(err)
		}
		if vm.GetObj(p).Promise.State != PromisePending {
			t.Fatal("then runs as a job")
		}
		if got := settled(t, vm, p, PromiseFulfilled); got.Num != 5 {
			t.Fatalf("result %v", got)
		}
		if !SameValue(sawThis, ObjValue(obj)) {
			t.Fatal("then called on the thenable")
		}
	})
	t.Run("rejects", func(t *testing.T) {
		vm := newTestVM()
		obj := thenable(vm, func(vm *VM, _ Value, args []Value) (Value, error) {
			return vm.Call(args[1], UndefValue(), []Value{vm.NewString("no")})
		})
		p := vm.NewPromise()
		_ = vm.ResolvePromise(p, ObjValue(obj))
		if got := settled(t, vm, p, PromiseRejected); vm.Text(got) != "no" {
			t.Fatalf("reason %v", got)
		}
	})
	t.Run("then throws", func(t *testing.T) {
		vm := newTestVM()
		obj := thenable(vm, func(*VM, Value, []Value) (Value, error) {
			return UndefValue(), &Thrown{Value: NumValue(3), Trace: "three"}
		})
		p := vm.NewPromise()
		_ = vm.ResolvePromise(p, ObjValue(obj))
		if got := settled(t, vm, p, PromiseRejected); got.Num != 3 {
			t.Fatalf("reason %v", got)
		}
		if th := vm.GetObj(p).Promise.Thrown; th == nil || th.Trace != "three" {
			t.Fatalf("thrown record: %+v", th)
		}
	})
	t.Run("then throws after settling", func(t *testing.T) {
		vm := newTestVM()
		obj := thenable(vm, func(vm *VM, _ Value, args []Value) (Value, error) {
			_, _ = vm.Call(args[0], UndefValue(), []Value{NumValue(1)})
			return UndefValue(), &Thrown{Value: NumValue(2)}
		})
		p := vm.NewPromise()
		_ = vm.ResolvePromise(p, ObjValue(obj))
		if got := settled(t, vm, p, PromiseFulfilled); got.Num != 1 {
			t.Fatalf("first settlement wins: %v", got)
		}
		if vm.GetObj(p).Promise.Thrown != nil {
			t.Fatal("no thrown record on a settled promise")
		}
	})
	t.Run("then fails", func(t *testing.T) {
		vm := newTestVM()
		boom := errors.New("host broke")
		obj := thenable(vm, func(*VM, Value, []Value) (Value, error) { return UndefValue(), boom })
		p := vm.NewPromise()
		_ = vm.ResolvePromise(p, ObjValue(obj))
		if err := vm.RunJobs(); err != boom {
			t.Fatalf("RunJobs: %v", err)
		}
		if vm.GetObj(p).Promise.State != PromisePending {
			t.Fatal("still pending")
		}
	})
	t.Run("then getter throws", func(t *testing.T) {
		vm := newTestVM()
		obj := vm.NewObject()
		getter := vm.NewNative("get", 0, func(*VM, Value, []Value) (Value, error) {
			return UndefValue(), &Thrown{Value: NumValue(4)}
		})
		vm.DefineAccessor(obj, vm.Names.Then, ObjValue(getter), UndefValue(), PropDefault)
		p := vm.NewPromise()
		if err := vm.ResolvePromise(p, ObjValue(obj)); err != nil {
			t.Fatal(err)
		}
		if pr := vm.GetObj(p).Promise; pr.State != PromiseRejected || pr.Result.Num != 4 {
			t.Fatalf("rejected at once: %+v", pr)
		}
	})
	t.Run("then getter fails", func(t *testing.T) {
		vm := newTestVM()
		obj := vm.NewObject()
		boom := errors.New("getter broke")
		getter := vm.NewNative("get", 0, func(*VM, Value, []Value) (Value, error) { return UndefValue(), boom })
		vm.DefineAccessor(obj, vm.Names.Then, ObjValue(getter), UndefValue(), PropDefault)
		p := vm.NewPromise()
		if err := vm.ResolvePromise(p, ObjValue(obj)); err != boom {
			t.Fatalf("ResolvePromise: %v", err)
		}
	})
	t.Run("non-callable then", func(t *testing.T) {
		vm := newTestVM()
		obj := vm.NewObject()
		vm.DefineProp(obj, vm.Names.Then, NumValue(1), PropDefault)
		p := vm.NewPromise()
		_ = vm.ResolvePromise(p, ObjValue(obj))
		if pr := vm.GetObj(p).Promise; pr.State != PromiseFulfilled || !SameValue(pr.Result, ObjValue(obj)) {
			t.Fatalf("fulfilled with the object: %+v", pr)
		}
	})
	t.Run("adopts a rejected promise", func(t *testing.T) {
		vm := newTestVM()
		src, p := vm.NewPromise(), vm.NewPromise()
		_ = vm.RejectPromise(src, NumValue(8))
		_ = vm.ResolvePromise(p, ObjValue(src))
		if got := settled(t, vm, p, PromiseRejected); got.Num != 8 {
			t.Fatalf("reason %v", got)
		}
	})
	t.Run("not pending or not a promise", func(t *testing.T) {
		vm := newTestVM()
		if err := vm.ResolvePromise(vm.NewObject(), NumValue(1)); err != nil {
			t.Fatal(err)
		}
		p := vm.NewPromise()
		_ = vm.ResolvePromise(p, NumValue(1))
		_ = vm.ResolvePromise(p, NumValue(2))
		_ = vm.RejectPromise(p, NumValue(3))
		if pr := vm.GetObj(p).Promise; pr.State != PromiseFulfilled || pr.Result.Num != 1 {
			t.Fatalf("settles once: %+v", pr)
		}
		vm.Subscribe(vm.NewObject(), Reaction{Kind: ReactionThen})
		if len(vm.Jobs) != 0 {
			t.Fatal("subscribing to a non-promise queues nothing")
		}
	})
}

func TestRunJobsThenReactions(t *testing.T) {
	type outcome struct {
		state PromiseState
		value float64
	}
	double := func(vm *VM) Value {
		return ObjValue(vm.NewNative("double", 1, func(_ *VM, _ Value, args []Value) (Value, error) {
			return NumValue(argAt(args, 0).Num * 2), nil
		}))
	}
	throwing := func(vm *VM) Value {
		return ObjValue(vm.NewNative("throw", 1, func(_ *VM, _ Value, args []Value) (Value, error) {
			return UndefValue(), &Thrown{Value: NumValue(argAt(args, 0).Num + 100)}
		}))
	}
	cases := []struct {
		name     string
		reject   bool
		onF, onR func(vm *VM) Value
		want     outcome
	}{
		{"fulfilled with handler", false, double, nil, outcome{PromiseFulfilled, 6}},
		{"rejected with handler", true, nil, double, outcome{PromiseFulfilled, 6}},
		{"fulfilled passes through", false, nil, double, outcome{PromiseFulfilled, 3}},
		{"rejected passes through", true, double, nil, outcome{PromiseRejected, 3}},
		{"handler throws", false, throwing, nil, outcome{PromiseRejected, 103}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			vm := newTestVM()
			src, derived := vm.NewPromise(), vm.NewPromise()
			r := Reaction{Kind: ReactionThen, Derived: derived}
			if c.onF != nil {
				r.OnFulfilled = c.onF(vm)
			}
			if c.onR != nil {
				r.OnRejected = c.onR(vm)
			}
			vm.Subscribe(src, r)
			if c.reject {
				_ = vm.RejectPromise(src, NumValue(3))
			} else {
				_ = vm.ResolvePromise(src, NumValue(3))
			}
			if err := vm.RunJobs(); err != nil {
				t.Fatal(err)
			}
			pr := vm.GetObj(derived).Promise
			if pr.State != c.want.state || pr.Result.Num != c.want.value {
				t.Fatalf("derived: %s %v", pr.State, pr.Result)
			}
		})
	}

	// Without a derived promise: no handler does nothing, a throw is dropped,
	// and any other failure stops the queue.
	vm := newTestVM()
	boom := errors.New("handler broke")
	failing := ObjValue(vm.NewNative("fail", 1, func(*VM, Value, []Value) (Value, error) { return UndefValue(), boom }))
	vm.Jobs = []Job{
		{State: PromiseFulfilled, Value: NumValue(1), Reaction: Reaction{Kind: ReactionThen, Derived: NoID}},
		{State: PromiseRejected, Value: NumValue(1), Reaction: Reaction{Kind: ReactionThen, OnRejected: throwing(vm), Derived: NoID}},
		{State: PromiseFulfilled, Value: NumValue(1), Reaction: Reaction{Kind: ReactionThen, OnFulfilled: failing, Derived: NoID}},
		{State: PromiseFulfilled, Reaction: Reaction{Kind: ReactionThen, Derived: NoID}},
	}
	if err := vm.RunJobs(); err != boom || len(vm.Jobs) != 1 {
		t.Fatalf("RunJobs: %v, %d left", err, len(vm.Jobs))
	}
	// With a derived promise, a failure that is not a throw is passed on too.
	derived := vm.NewPromise()
	vm.Jobs = []Job{{State: PromiseFulfilled, Reaction: Reaction{Kind: ReactionThen, OnFulfilled: failing, Derived: derived}}}
	if err := vm.RunJobs(); err != boom || vm.GetObj(derived).Promise.State != PromisePending {
		t.Fatalf("derived failure: %v", err)
	}

	// Await reactions need a coroutine runner.
	vm.Jobs = []Job{{State: PromiseRejected, Value: NumValue(5), Reaction: Reaction{Kind: ReactionAwait, Coroutine: 3}}}
	if err := vm.RunJobs(); err == nil || err.Error() != "no coroutine runner to resume an await" {
		t.Fatalf("no runner: %v", err)
	}
	var resumed []string
	vm.Resume = func(_ *VM, c uint32, s PromiseState, v Value) error {
		resumed = append(resumed, FormatNumber(float64(c))+" "+s.String()+" "+FormatNumber(v.Num))
		return nil
	}
	vm.Jobs = []Job{{State: PromiseRejected, Value: NumValue(5), Reaction: Reaction{Kind: ReactionAwait, Coroutine: 3}}}
	if err := vm.RunJobs(); err != nil || len(resumed) != 1 || resumed[0] != "3 rejected 5" {
		t.Fatalf("resume: %v %v", err, resumed)
	}
}

func TestFormatNumberEdges(t *testing.T) {
	cases := []struct {
		n    float64
		want string
	}{
		{math.NaN(), "NaN"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{1, "1"},
		{-42.5, "-42.5"},
		{0.1, "0.1"},
		{1e-6, "0.000001"},
		{1e-7, "1e-7"},
		{-2.5e-10, "-2.5e-10"},
		{5e-324, "5e-324"},
		{123456789012345680000, "123456789012345680000"},
		{1e21, "1e+21"},
		{-1e21, "-1e+21"},
		{1.5e300, "1.5e+300"},
		{math.MaxFloat64, "1.7976931348623157e+308"},
	}
	for _, c := range cases {
		if got := FormatNumber(c.n); got != c.want {
			t.Errorf("FormatNumber(%v) = %q want %q", c.n, got, c.want)
		}
	}
}

func TestFormatValueShapes(t *testing.T) {
	vm := newTestVM()
	key := func(s string) Atom { return vm.Atoms.Intern(s) }
	obj := func(pairs ...any) Value {
		id := vm.NewObject()
		for i := 0; i < len(pairs); i += 2 {
			vm.DefineProp(id, key(pairs[i].(string)), pairs[i+1].(Value), PropDefault)
		}
		return ObjValue(id)
	}
	deep := obj("a", obj("b", obj("c", obj("d", NumValue(1)))))
	deepArr := obj("a", obj("b", obj("c", ObjValue(vm.NewArray(nil)))))
	cyc := vm.NewObject()
	vm.DefineProp(cyc, key("self"), ObjValue(cyc), PropDefault)
	many := make([]Value, 101)
	for i := range many {
		many[i] = NumValue(0)
	}
	acc := vm.NewObject()
	vm.DefineAccessor(acc, key("x"), UndefValue(), UndefValue(), PropDefault|PropEnumerable)
	hidden := vm.NewObject()
	vm.DefineProp(hidden, key("h"), NumValue(1), PropHidden)
	vm.DefineProp(hidden, SymIterator, NumValue(1), PropDefault)
	fulfilled := vm.NewPromise()
	_ = vm.ResolvePromise(fulfilled, vm.NewString("ok"))
	noMsg := vm.NewError("RangeError", "")

	cases := []struct {
		v    Value
		want string
	}{
		{UninitValue(), "undefined"},
		{SymValue(SymAsyncIterator), "Symbol(Symbol.asyncIterator)"},
		{vm.NewBigInt(big.NewInt(5)), "5n"},
		{BigValue(999), "n"},
		{vm.NewString("top"), "top"},
		{ObjValue(vm.NewArray([]Value{vm.NewString("a"), NullValue(), BoolValue(true)})), "[ \"a\", null, true ]"},
		{deep, "{ a: { b: { c: [Object] } } }"},
		{deepArr, "{ a: { b: { c: [Array] } } }"},
		{ObjValue(cyc), "{ self: [Circular] }"},
		{ObjValue(acc), "{ x: [Getter/Setter] }"},
		{ObjValue(hidden), "{}"},
		{ObjValue(vm.NewPromise()), "Promise { <pending> }"},
		{ObjValue(fulfilled), "Promise { \"ok\" }"},
		{ObjValue(noMsg), "RangeError"},
		{ObjValue(vm.NewNative("", 0, nil)), "[Function (anonymous)]"},
		{ObjValue(ID(1 << 30)), "[object]"},
	}
	for _, c := range cases {
		if got := vm.FormatValue(c.v); got != c.want {
			t.Errorf("FormatValue = %q want %q", got, c.want)
		}
	}
	if got := vm.FormatValue(ObjValue(vm.NewArray(many))); !strings.HasSuffix(got, ", 0, ... 1 more items ]") {
		t.Errorf("long array: %q", got)
	}
}

func TestRootIDsCoverEveryRoot(t *testing.T) {
	vm := newTestVM()
	ids := make([]ID, 9)
	for i := range ids {
		ids[i] = vm.NewObject()
	}
	vm.Cells = []Value{ObjValue(ids[0]), NumValue(1)}
	vm.Stack = []Value{ObjValue(ids[1])}
	vm.Frames = []Frame{{Callee: ids[2], This: ObjValue(ids[3])}, {Callee: NoID}}
	vm.Coroutines = []Coroutine{
		{Promise: ids[4], Saved: &SavedCoroutine{Frames: []Frame{{Callee: ids[5]}}, Stack: []Value{ObjValue(ids[6])}}},
		{Promise: NoID},
	}
	vm.Jobs = []Job{{Value: ObjValue(ids[7]), Reaction: Reaction{Derived: ids[8]}}, {Reaction: Reaction{Derived: NoID}}}
	roots := map[ID]bool{}
	for _, id := range vm.RootIDs() {
		roots[id] = true
	}
	for i, id := range ids {
		if !roots[id] {
			t.Errorf("root %d missing", i)
		}
	}
}
