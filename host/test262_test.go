package host

import (
	"errors"
	"math"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"
)

// harnessVM returns a VM with the test262 harness installed.
func harnessVM(t *testing.T) (*VM, *Test262State) {
	t.Helper()
	vm := NewVM(nil, DefaultLimits(), nil)
	state := &Test262State{}
	InstallTest262Harness(vm, state)
	return vm, state
}

// t262Global returns the harness global name.
func t262Global(t *testing.T, vm *VM, name string) Value {
	t.Helper()
	v, ok := vm.Globals[vm.Atoms.Intern(name)]
	if !ok {
		t.Fatalf("global %s missing", name)
	}
	return v
}

// t262Member returns obj.key.
func t262Member(t *testing.T, vm *VM, obj Value, key string) Value {
	t.Helper()
	id, ok := obj.AsObj()
	if !ok {
		t.Fatalf("not an object: %v", obj)
	}
	v, err := vm.Get(id, vm.Atoms.Intern(key))
	if err != nil {
		t.Fatalf("get %s: %v", key, err)
	}
	return v
}

// t262Thrown returns the "name: message" of the error err throws.
func t262Thrown(t *testing.T, vm *VM, err error) string {
	t.Helper()
	th, ok := err.(*Thrown)
	if !ok {
		t.Fatalf("not a throw: %v", err)
	}
	id, ok := th.Value.AsObj()
	if !ok {
		t.Fatalf("thrown a non-object: %v", th.Value)
	}
	return vm.ErrorToString(id)
}

// t262Call calls fn, failing the test on an error.
func t262Call(t *testing.T, vm *VM, fn Value, args ...Value) Value {
	t.Helper()
	v, err := vm.Call(fn, UndefValue(), args)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	return v
}

// t262Fail calls fn and returns the message of the Test262Error it throws.
func t262Fail(t *testing.T, vm *VM, fn Value, args ...Value) string {
	t.Helper()
	_, err := vm.Call(fn, UndefValue(), args)
	if err == nil {
		t.Fatal("expected a throw")
	}
	return t262Thrown(t, vm, err)
}

func TestTest262StateFirstCallWins(t *testing.T) {
	s := &Test262State{}
	if called, e := s.Result(); called || e != nil {
		t.Fatalf("fresh state: %v %v", called, e)
	}
	s.Done(nil)
	first := "second"
	s.Done(&first)
	if called, e := s.Result(); !called || e != nil {
		t.Fatalf("first call without error wins: %v %v", called, e)
	}

	s2 := &Test262State{}
	msg := "boom"
	s2.Done(&msg)
	s2.Done(nil)
	if called, e := s2.Result(); !called || e == nil || *e != "boom" {
		t.Fatalf("first call with error wins: %v %v", called, e)
	}

	// Concurrent calls record exactly one of them.
	s3 := &Test262State{}
	var wg sync.WaitGroup
	msgs := make([]string, 32)
	for i := range msgs {
		msgs[i] = strings.Repeat("x", i+1)
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s3.Done(&msgs[i])
			s3.Result()
		}(i)
	}
	wg.Wait()
	called, e := s3.Result()
	if !called || e == nil || len(*e) < 1 || len(*e) > len(msgs) {
		t.Fatalf("concurrent: %v %v", called, e)
	}
}

func TestRunTest262Completion(t *testing.T) {
	var gotCode string
	run := RunTest262("1 + 1", 5000, func(vm *VM, code string) error {
		gotCode = code
		if vm.Limits.TimeoutMS != 5000 {
			t.Errorf("timeout limit: %d", vm.Limits.TimeoutMS)
		}
		// The harness is installed: $DONE records the call.
		_, err := vm.Call(vm.Globals[vm.Atoms.Intern("$DONE")], UndefValue(), nil)
		return err
	})
	if gotCode != "1 + 1" || run.Err != nil || !run.DoneCalled || run.DoneError != nil {
		t.Fatalf("run: %+v code %q", run, gotCode)
	}

	// $DONE with an error shows it.
	run = RunTest262("", 0, func(vm *VM, _ string) error {
		_, err := vm.Call(vm.Globals[vm.Atoms.Intern("$DONE")], UndefValue(), []Value{vm.NewString("bad")})
		return err
	})
	if run.Err != nil || !run.DoneCalled || run.DoneError == nil || *run.DoneError != `"bad"` {
		t.Fatalf("done error: %+v", run)
	}
}

func TestRunTest262ZeroTimeoutWaits(t *testing.T) {
	run := RunTest262("", 0, func(vm *VM, _ string) error {
		if vm.Limits.TimeoutMS != 0 {
			t.Errorf("timeout limit: %d", vm.Limits.TimeoutMS)
		}
		time.Sleep(20 * time.Millisecond)
		return nil
	})
	if run.Err != nil || run.DoneCalled {
		t.Fatalf("zero timeout: %+v", run)
	}
}

func TestRunTest262Timeout(t *testing.T) {
	saved := test262Grace
	test262Grace = 10 * time.Millisecond
	defer func() { test262Grace = saved }()

	release := make(chan struct{})
	finished := make(chan struct{})
	defer func() {
		close(release)
		<-finished
	}()
	run := RunTest262("", 1, func(vm *VM, _ string) error {
		defer close(finished)
		<-release
		return nil
	})
	if run.Err == nil || run.Err.Kind != DiagTimeout || run.Err.Message != "The run exceeded its time limit of 1 ms." {
		t.Fatalf("timeout: %+v", run.Err)
	}
	if run.DoneCalled {
		t.Fatal("no $DONE call")
	}
}

func TestRunTest262PanicIsInternal(t *testing.T) {
	for _, timeout := range []uint64{0, 5000} {
		run := RunTest262("", timeout, func(*VM, string) error { panic("kaboom") })
		if run.Err == nil || run.Err.Kind != DiagUncaught || run.Err.Message != "Internal interpreter error." {
			t.Fatalf("panic (timeout %d): %+v", timeout, run.Err)
		}
	}
}

func TestRunTest262Failures(t *testing.T) {
	cases := []struct {
		name string
		exec func(vm *VM, code string) error
		kind DiagnosticKind
		msg  string
	}{
		{"fatal wins", func(vm *VM, _ string) error {
			vm.Fatal = &Diagnostic{Kind: DiagHeapLimit, Message: "too big"}
			return errors.New("ignored")
		}, DiagHeapLimit, "too big"},
		{"fatal without error", func(vm *VM, _ string) error {
			vm.Fatal = &Diagnostic{Kind: DiagStepLimit, Message: "steps"}
			return nil
		}, DiagStepLimit, "steps"},
		{"diagnostic", func(*VM, string) error {
			return &Diagnostic{Kind: DiagSyntaxError, Message: "bad token"}
		}, DiagSyntaxError, "bad token"},
		{"error without failure", func(vm *VM, _ string) error {
			return &Thrown{Value: ObjValue(vm.NewError("RangeError", "out"))}
		}, DiagUncaught, "RangeError: out"},
		{"error with failure kind", func(vm *VM, _ string) error {
			return &Thrown{Value: typeError(vm, "nope")}
		}, DiagTypeError, "TypeError: nope"},
		{"thrown number", func(*VM, string) error {
			return &Thrown{Value: NumValue(3)}
		}, DiagUncaught, "Uncaught: 3"},
		{"thrown string", func(vm *VM, _ string) error {
			return &Thrown{Value: vm.NewString("s\"x")}
		}, DiagUncaught, `Uncaught: "s\"x"`},
		{"thrown plain object", func(vm *VM, _ string) error {
			return &Thrown{Value: ObjValue(vm.NewObject())}
		}, DiagUncaught, "Uncaught: object"},
		{"generic error", func(*VM, string) error {
			return errors.New("disk on fire")
		}, DiagInternal, "disk on fire"},
		{"$DONOTEVALUATE", func(vm *VM, _ string) error {
			_, err := vm.Call(vm.Globals[vm.Atoms.Intern("$DONOTEVALUATE")], UndefValue(), nil)
			return err
		}, DiagUncaught, `Uncaught: "Test262: This statement should not be evaluated."`},
		{"harness failure", func(vm *VM, _ string) error {
			_, err := vm.Call(vm.Globals[vm.Atoms.Intern("$assert")], UndefValue(), []Value{BoolValue(false), vm.NewString("why")})
			return err
		}, DiagUncaught, "Test262Error: why"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run := RunTest262("", 5000, c.exec)
			if run.Err == nil || run.Err.Kind != c.kind || run.Err.Message != c.msg {
				t.Fatalf("got %+v want %v %q", run.Err, c.kind, c.msg)
			}
		})
	}
}

func TestTest262ErrorConstructor(t *testing.T) {
	vm, _ := harnessVM(t)
	ctor := t262Global(t, vm, "Test262Error")
	ctorID, _ := ctor.AsObj()
	if o := vm.GetObj(ctorID); o.Native == nil || !o.Native.Ctor {
		t.Fatal("Test262Error is a constructor")
	}
	proto := t262Member(t, vm, ctor, "prototype")
	if !SameValue(t262Member(t, vm, proto, "constructor"), ctor) {
		t.Fatal("prototype.constructor is Test262Error")
	}
	if vm.Text(t262Member(t, vm, proto, "name")) != "Test262Error" || vm.Text(t262Member(t, vm, proto, "message")) != "" {
		t.Fatal("prototype name and message")
	}

	withMsg := t262Call(t, vm, ctor, vm.NewString("oops"))
	id, ok := withMsg.AsObj()
	if !ok || vm.GetObj(id).Kind != KindError || vm.GetObj(id).Proto != ID(proto.Ref) {
		t.Fatalf("instance: %+v", vm.GetObj(id))
	}
	if got := vm.ErrorToString(id); got != "Test262Error: oops" {
		t.Fatalf("with message: %q", got)
	}
	if f := vm.GetObj(id).Failure; f == nil || f.Kind != DiagUncaught {
		t.Fatalf("failure: %+v", f)
	}
	if !SameValue(t262Member(t, vm, withMsg, "constructor"), ctor) {
		t.Fatal("instance constructor")
	}

	noMsg := t262Call(t, vm, ctor)
	if got := vm.ErrorToString(ID(noMsg.Ref)); got != "Test262Error" {
		t.Fatalf("without message: %q", got)
	}
	// A non-string message is converted.
	numMsg := t262Call(t, vm, ctor, NumValue(42))
	if got := vm.ErrorToString(ID(numMsg.Ref)); got != "Test262Error: 42" {
		t.Fatalf("number message: %q", got)
	}

	thrower := t262Member(t, vm, ctor, "thrower")
	if got := t262Fail(t, vm, thrower, vm.NewString("thrown")); got != "Test262Error: thrown" {
		t.Fatalf("thrower: %q", got)
	}
	if got := t262Fail(t, vm, thrower); got != "Test262Error: undefined" {
		t.Fatalf("thrower without message: %q", got)
	}

	// Outside a harness call the error falls back to Object.prototype.
	vm.CurrentCallee = NoID
	if v := harnessError(vm, "loose"); vm.GetObj(ID(v.Ref)).Proto != vm.Realm.ObjectProto {
		t.Fatal("fallback prototype")
	}
}

func TestCompareArray(t *testing.T) {
	vm, _ := harnessVM(t)
	compare := t262Global(t, vm, "compareArray")
	arr := func(items ...Value) Value { return ObjValue(vm.NewArray(items)) }
	one, two := NumValue(1), NumValue(2)
	hole := UninitValue()
	cases := []struct {
		name string
		a, b Value
		want bool
	}{
		{"equal", arr(one, vm.NewString("a")), arr(one, vm.NewString("a")), true},
		{"empty", arr(), arr(), true},
		{"unequal", arr(one, two), arr(one, one), false},
		{"length", arr(one), arr(one, two), false},
		{"hole in actual skipped", arr(hole, two), arr(one, two), true},
		{"hole in expected reads undefined", arr(UndefValue()), arr(hole), true},
		{"hole in expected vs value", arr(one), arr(hole), false},
		{"NaN", arr(NumValue(math.NaN())), arr(NumValue(math.NaN())), true},
		{"signed zero", arr(NumValue(0)), arr(NumValue(math.Copysign(0, -1))), false},
		{"non-array actual", ObjValue(vm.NewObject()), arr(), false},
		{"non-object", NumValue(1), arr(), false},
		{"non-object expected", arr(), UndefValue(), false},
		{"dangling id", ObjValue(ID(1 << 30)), arr(), false},
	}
	for _, c := range cases {
		got := t262Call(t, vm, compare, c.a, c.b)
		if got.Kind != ValBool || got.Bool != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}

	format := t262Member(t, vm, compare, "format")
	if got := vm.Text(t262Call(t, vm, format, arr(one, vm.NewString("x"), hole))); got != `[1, "x", ]` {
		t.Fatalf("format: %q", got)
	}
}

func TestAssertTrue(t *testing.T) {
	vm, _ := harnessVM(t)
	assert := t262Global(t, vm, "$assert")
	t262Call(t, vm, assert, BoolValue(true))
	if got := t262Fail(t, vm, assert, BoolValue(false)); got != "Test262Error: Expected true but got false" {
		t.Fatalf("no message: %q", got)
	}
	// A truthy value that is not true fails too.
	if got := t262Fail(t, vm, assert, NumValue(1)); got != "Test262Error: Expected true but got 1" {
		t.Fatalf("truthy: %q", got)
	}
	if got := t262Fail(t, vm, assert, BoolValue(false), vm.NewString("custom")); got != "Test262Error: custom" {
		t.Fatalf("message: %q", got)
	}
	// The thrown error is a Test262Error.
	_, err := vm.Call(assert, UndefValue(), nil)
	th := err.(*Thrown)
	if !SameValue(t262Member(t, vm, th.Value, "constructor"), t262Global(t, vm, "Test262Error")) {
		t.Fatal("thrown constructor")
	}
}

func TestAssertSameValue(t *testing.T) {
	vm, _ := harnessVM(t)
	assert := t262Global(t, vm, "$assert")
	same := t262Member(t, vm, assert, "sameValue")
	notSame := t262Member(t, vm, assert, "notSameValue")
	negZero := NumValue(math.Copysign(0, -1))
	big1, big1b, big2 := vm.NewBigInt(big.NewInt(10)), vm.NewBigInt(big.NewInt(10)), vm.NewBigInt(big.NewInt(11))
	obj := ObjValue(vm.NewObject())

	pass := [][2]Value{
		{NumValue(math.NaN()), NumValue(math.NaN())},
		{NumValue(0), NumValue(0)},
		{negZero, negZero},
		{vm.NewString("abc"), vm.NewString("abc")},
		{big1, big1},
		{big1, big1b},
		{UndefValue(), UndefValue()},
		{NullValue(), NullValue()},
		{BoolValue(true), BoolValue(true)},
		{obj, obj},
		{SymValue(SymIterator), SymValue(SymIterator)},
	}
	for i, p := range pass {
		t262Call(t, vm, same, p[0], p[1])
		if got := t262Fail(t, vm, notSame, p[0], p[1]); !strings.HasSuffix(got, "to be false") {
			t.Errorf("notSameValue %d: %q", i, got)
		}
	}
	fail := [][2]Value{
		{NumValue(0), negZero},
		{NumValue(1), NumValue(2)},
		{vm.NewString("a"), vm.NewString("b")},
		{big1, big2},
		{big1, BigValue(999)},
		{UndefValue(), NullValue()},
		{BoolValue(true), BoolValue(false)},
		{NumValue(1), vm.NewString("1")},
		{obj, ObjValue(vm.NewObject())},
	}
	for i, p := range fail {
		t262Fail(t, vm, same, p[0], p[1])
		t262Call(t, vm, notSame, p[0], p[1])
		_ = i
	}

	if got := t262Fail(t, vm, same, NumValue(0), negZero); got != "Test262Error: Expected SameValue(«0», «-0») to be true" {
		t.Fatalf("no message: %q", got)
	}
	if got := t262Fail(t, vm, same, vm.NewString("a"), big2, vm.NewString("ctx")); got != `Test262Error: ctx Expected SameValue(«"a"», «11n») to be true` {
		t.Fatalf("message: %q", got)
	}
	if got := t262Fail(t, vm, notSame, NumValue(1), NumValue(1), vm.NewString("m")); got != "Test262Error: m Expected SameValue(«1», «1») to be false" {
		t.Fatalf("notSameValue message: %q", got)
	}
}

func TestAssertCompareArray(t *testing.T) {
	vm, _ := harnessVM(t)
	ca := t262Member(t, vm, t262Global(t, vm, "$assert"), "compareArray")
	a := ObjValue(vm.NewArray([]Value{NumValue(1), NumValue(2)}))
	b := ObjValue(vm.NewArray([]Value{NumValue(1), NumValue(2)}))
	c := ObjValue(vm.NewArray([]Value{NumValue(1)}))
	t262Call(t, vm, ca, a, b)
	if got := t262Fail(t, vm, ca, a, c, vm.NewString("ctx")); got != "Test262Error: Actual [1, 2] and expected [1] should have the same contents. ctx " {
		t.Fatalf("message: %q", got)
	}
	if got := t262Fail(t, vm, ca, a, c); got != "Test262Error: Actual [1, 2] and expected [1] should have the same contents. " {
		t.Fatalf("no message: %q", got)
	}
}

func TestAssertNotThrownAndExpectedName(t *testing.T) {
	vm, _ := harnessVM(t)
	notThrown := t262Member(t, vm, t262Global(t, vm, "$assert"), "notThrown")
	ctor := t262Global(t, vm, "Test262Error")
	if got := t262Fail(t, vm, notThrown, ctor); got != "Test262Error: Expected a Test262Error to be thrown but no exception was thrown at all" {
		t.Fatalf("callable: %q", got)
	}
	if got := t262Fail(t, vm, notThrown, vm.NewString("x"), vm.NewString("ctx")); got != `Test262Error: ctx Expected a "x" to be thrown but no exception was thrown at all` {
		t.Fatalf("non-callable: %q", got)
	}

	// A callable whose name is not a string, or whose name getter throws.
	numName := vm.NewNative("f", 0, nil)
	vm.DefineProp(numName, vm.Names.Name, NumValue(7), PropConfigurable)
	if got := expectedName(vm, ObjValue(numName)); got != "7" {
		t.Fatalf("number name: %q", got)
	}
	badName := vm.NewNative("g", 0, nil)
	thrower := vm.NewNative("get", 0, func(vm *VM, _ Value, _ []Value) (Value, error) {
		return UndefValue(), &Thrown{Value: NumValue(1)}
	})
	vm.DefineAccessor(badName, vm.Names.Name, ObjValue(thrower), UndefValue(), PropConfigurable)
	if got := expectedName(vm, ObjValue(badName)); got != "" {
		t.Fatalf("throwing name: %q", got)
	}
	if got := expectedName(vm, ObjValue(vm.NewObject())); got != "object" {
		t.Fatalf("plain object: %q", got)
	}
}

func TestAssertThrown(t *testing.T) {
	vm, _ := harnessVM(t)
	thrown := t262Member(t, vm, t262Global(t, vm, "$assert"), "thrown")
	ctor := t262Global(t, vm, "Test262Error")
	instance := t262Call(t, vm, ctor, vm.NewString("e"))

	if got := t262Fail(t, vm, thrown, ctor, UndefValue(), NumValue(1)); got != "Test262Error: Thrown value was not an object!" {
		t.Fatalf("non-object: %q", got)
	}
	if got := t262Fail(t, vm, thrown, ctor, vm.NewString("ctx"), NumValue(1)); got != "Test262Error: ctx Thrown value was not an object!" {
		t.Fatalf("non-object with message: %q", got)
	}
	t262Call(t, vm, thrown, ctor, UndefValue(), instance)

	other := vm.NewNative("TypeError", 1, nil)
	if got := t262Fail(t, vm, thrown, ObjValue(other), UndefValue(), instance); got != "Test262Error: Expected a TypeError but got a Test262Error (Test262Error: e)" {
		t.Fatalf("mismatch: %q", got)
	}

	// A constructor getter that throws passes its throw on.
	obj := vm.NewObject()
	boom := vm.NewNative("get", 0, func(vm *VM, _ Value, _ []Value) (Value, error) {
		return UndefValue(), &Thrown{Value: vm.NewString("getter")}
	})
	vm.DefineAccessor(obj, vm.Names.Constructor, ObjValue(boom), UndefValue(), PropConfigurable)
	_, err := vm.Call(thrown, UndefValue(), []Value{ctor, UndefValue(), ObjValue(obj)})
	if th, ok := err.(*Thrown); !ok || vm.Text(th.Value) != "getter" {
		t.Fatalf("getter throw: %v", err)
	}
}

func TestAssertThrows(t *testing.T) {
	vm, _ := harnessVM(t)
	throws := t262Member(t, vm, t262Global(t, vm, "$assert"), "throws")
	ctor := t262Global(t, vm, "Test262Error")
	thrower := t262Member(t, vm, ctor, "thrower")

	if got := t262Fail(t, vm, throws, ctor, NumValue(1)); got != "Test262Error: assert.throws requires two arguments: the error constructor and a function to run" {
		t.Fatalf("non-callable: %q", got)
	}
	if got := t262Fail(t, vm, throws, ctor, UndefValue(), vm.NewString("ctx")); !strings.HasPrefix(got, "Test262Error: ctx assert.throws") {
		t.Fatalf("non-callable with message: %q", got)
	}

	quiet := ObjValue(vm.NewNative("quiet", 0, func(*VM, Value, []Value) (Value, error) { return UndefValue(), nil }))
	if got := t262Fail(t, vm, throws, ctor, quiet); got != "Test262Error: Expected a Test262Error to be thrown but no exception was thrown at all" {
		t.Fatalf("no throw: %q", got)
	}

	// The function is called with undefined as this and no arguments.
	var sawThis Value
	var sawArgs int
	matching := ObjValue(vm.NewNative("m", 0, func(vm *VM, this Value, args []Value) (Value, error) {
		sawThis, sawArgs = this, len(args)
		_, err := vm.Call(thrower, UndefValue(), []Value{vm.NewString("x")})
		return UndefValue(), err
	}))
	t262Call(t, vm, throws, ctor, matching)
	if sawThis.Kind != ValUndef || sawArgs != 0 {
		t.Fatalf("call shape: %v %d", sawThis, sawArgs)
	}

	other := ObjValue(vm.NewNative("RangeError", 1, nil))
	if got := t262Fail(t, vm, throws, other, matching, vm.NewString("ctx")); got != "Test262Error: ctx Expected a RangeError but got a Test262Error (Test262Error: x)" {
		t.Fatalf("mismatch: %q", got)
	}

	nonObj := ObjValue(vm.NewNative("n", 0, func(*VM, Value, []Value) (Value, error) {
		return UndefValue(), &Thrown{Value: NumValue(5)}
	}))
	if got := t262Fail(t, vm, throws, ctor, nonObj); got != "Test262Error: Thrown value was not an object!" {
		t.Fatalf("non-object throw: %q", got)
	}

	// A failure that is not a throw passes through untouched.
	sentinel := errors.New("host failure")
	broken := ObjValue(vm.NewNative("b", 0, func(*VM, Value, []Value) (Value, error) { return UndefValue(), sentinel }))
	if _, err := vm.Call(throws, UndefValue(), []Value{ctor, broken}); err != sentinel {
		t.Fatalf("non-thrown error: %v", err)
	}
}

func TestDoneAndDoNotEvaluate(t *testing.T) {
	vm, state := harnessVM(t)
	done := t262Global(t, vm, "$DONE")
	t262Call(t, vm, done, UndefValue())
	if called, e := state.Result(); !called || e != nil {
		t.Fatalf("no arg: %v %v", called, e)
	}
	// Later calls are ignored.
	t262Call(t, vm, done, vm.NewString("late"))
	if _, e := state.Result(); e != nil {
		t.Fatal("second call ignored")
	}

	vm2, state2 := harnessVM(t)
	err := t262Call(t, vm2, t262Global(t, vm2, "Test262Error"), vm2.NewString("failed"))
	t262Call(t, vm2, t262Global(t, vm2, "$DONE"), err)
	if called, e := state2.Result(); !called || e == nil || *e != "Test262Error: failed" {
		t.Fatalf("error arg: %v %v", called, e)
	}

	_, thrownErr := vm.Call(t262Global(t, vm, "$DONOTEVALUATE"), UndefValue(), nil)
	th, ok := thrownErr.(*Thrown)
	if !ok || vm.Text(th.Value) != "Test262: This statement should not be evaluated." {
		t.Fatalf("$DONOTEVALUATE: %v", thrownErr)
	}
}

func TestStringOf(t *testing.T) {
	vm := newTestVM()
	errID := vm.NewError("TypeError", "bad")
	cases := []struct {
		v    Value
		want string
	}{
		{UndefValue(), "undefined"},
		{NullValue(), "null"},
		{BoolValue(true), "true"},
		{BoolValue(false), "false"},
		{NumValue(1.5), "1.5"},
		{vm.NewString("txt"), "txt"},
		{vm.NewBigInt(big.NewInt(-9)), "-9"},
		{BigValue(12345), "n"},
		{ObjValue(errID), "TypeError: bad"},
		{ObjValue(vm.NewArray([]Value{NumValue(1)})), "[ 1 ]"},
		{SymValue(SymIterator), "Symbol(Symbol.iterator)"},
	}
	for _, c := range cases {
		if got := stringOf(vm, c.v); got != c.want {
			t.Errorf("stringOf(%v) = %q want %q", c.v, got, c.want)
		}
	}
}

func TestQuoteJSON(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", `""`},
		{"plain é ✓", `"plain é ✓"`},
		{"a\"b", `"a\"b"`},
		{"a\\b", `"a\\b"`},
		{"n\nr\rt\t", `"n\nr\rt\t"`},
		{"b\bf\f", `"b\bf\f"`},
		{"\x00\x01\x1f ", `"\u0000\u0001\u001f "`},
		{"bad\xffbyte", `"bad\u00ffbyte"`},
		{"\xc3", `"\u00c3"`},
		{"\U0001F600", "\"\U0001F600\""},
	}
	for _, c := range cases {
		if got := quoteJSON(c.in); got != c.want {
			t.Errorf("quoteJSON(%q) = %s want %s", c.in, got, c.want)
		}
	}
}

func TestShowTest262Value(t *testing.T) {
	vm := newTestVM()
	show := func(v Value) string { return ShowTest262Value(vm, v) }

	if got := show(NumValue(math.Copysign(0, -1))); got != "-0" {
		t.Fatalf("-0: %q", got)
	}
	if got := show(NumValue(0)); got != "0" {
		t.Fatalf("+0: %q", got)
	}
	if got := show(NumValue(math.NaN())); got != "NaN" {
		t.Fatalf("NaN: %q", got)
	}
	if got := show(vm.NewString("q\"\n")); got != `"q\"\n"` {
		t.Fatalf("string: %q", got)
	}
	if got := show(vm.NewBigInt(big.NewInt(77))); got != "77n" {
		t.Fatalf("bigint: %q", got)
	}
	for v, want := range map[Value]string{BoolValue(true): "true", BoolValue(false): "false", NullValue(): "null", UndefValue(): "undefined"} {
		if got := show(v); got != want {
			t.Errorf("show(%v) = %q", v, got)
		}
	}
	if got := show(ObjValue(ID(1 << 30))); got != "[object]" {
		t.Fatalf("dangling object: %q", got)
	}

	// Arrays: holes show as nothing, nesting recurses, a cycle stops at the depth bound.
	inner := vm.NewArray([]Value{NumValue(1), vm.NewString("s")})
	outer := vm.NewArray([]Value{ObjValue(inner), UninitValue(), NumValue(math.Copysign(0, -1))})
	if got := show(ObjValue(outer)); got != `[[1, "s"], , -0]` {
		t.Fatalf("nested: %q", got)
	}
	if got := show(ObjValue(vm.NewArray(nil))); got != "[]" {
		t.Fatalf("empty: %q", got)
	}
	self := vm.NewArray(nil)
	vm.GetObj(self).Elems = []Value{ObjValue(self)}
	want := strings.Repeat("[", maxShowDepth) + "[...]" + strings.Repeat("]", maxShowDepth)
	if got := show(ObjValue(self)); got != want {
		t.Fatalf("cycle: %q", got)
	}

	// Functions.
	prog := vm.Alloc(NewObj(KindFunction, vm.Realm.FunctionProto))
	if got := show(ObjValue(prog)); got != "program function" {
		t.Fatalf("program function: %q", got)
	}
	named := vm.NewNative("myFn", 0, nil)
	if got := show(ObjValue(named)); got != "myFn" {
		t.Fatalf("named native: %q", got)
	}
	unnamed := vm.NewNative("gone", 0, nil)
	vm.GetObj(unnamed).Delete(vm.Names.Name)
	if got := show(ObjValue(unnamed)); got != "" {
		t.Fatalf("unnamed native: %q", got)
	}
	getterNamed := vm.NewNative("x", 0, nil)
	vm.DefineAccessor(getterNamed, vm.Names.Name, UndefValue(), UndefValue(), PropConfigurable)
	if got := show(ObjValue(getterNamed)); got != "" {
		t.Fatalf("getter-named native: %q", got)
	}
	bound := NewObj(KindBound, vm.Realm.FunctionProto)
	bound.Bound = &BoundFn{Target: named}
	boundID := vm.Alloc(bound)
	vm.DefineProp(boundID, vm.Names.Name, vm.NewString("bound myFn"), PropConfigurable)
	if got := show(ObjValue(boundID)); got != "bound myFn" {
		t.Fatalf("bound: %q", got)
	}

	// Objects with a message show "name: message".
	errID := vm.NewError("RangeError", "too far")
	if got := show(ObjValue(errID)); got != "RangeError: too far" {
		t.Fatalf("error: %q", got)
	}
	msgOnly := vm.NewObject()
	vm.DefineProp(msgOnly, vm.Names.Message, vm.NewString("hello"), PropDefault)
	if got := show(ObjValue(msgOnly)); got != "object: hello" {
		t.Fatalf("message only: %q", got)
	}
	undefName := vm.NewObject()
	vm.DefineProp(undefName, vm.Names.Message, vm.NewString("m"), PropDefault)
	vm.DefineProp(undefName, vm.Names.Name, UndefValue(), PropDefault)
	if got := show(ObjValue(undefName)); got != "object: m" {
		t.Fatalf("undefined name: %q", got)
	}
	numName := vm.NewObject()
	vm.DefineProp(numName, vm.Names.Message, vm.NewString("m"), PropDefault)
	vm.DefineProp(numName, vm.Names.Name, NumValue(3), PropDefault)
	if got := show(ObjValue(numName)); got != "3: m" {
		t.Fatalf("number name: %q", got)
	}
	accName := vm.NewObject()
	vm.DefineProp(accName, vm.Names.Message, vm.NewString("m"), PropDefault)
	vm.DefineAccessor(accName, vm.Names.Name, UndefValue(), UndefValue(), PropDefault)
	if got := show(ObjValue(accName)); got != "object: m" {
		t.Fatalf("accessor name: %q", got)
	}
	if got := show(ObjValue(vm.NewObject())); got != "object" {
		t.Fatalf("plain: %q", got)
	}
	numMsg := vm.NewObject()
	vm.DefineProp(numMsg, vm.Names.Message, NumValue(1), PropDefault)
	if got := show(ObjValue(numMsg)); got != "object" {
		t.Fatalf("non-string message: %q", got)
	}
	accMsg := vm.NewObject()
	vm.DefineAccessor(accMsg, vm.Names.Message, UndefValue(), UndefValue(), PropDefault)
	if got := show(ObjValue(accMsg)); got != "object" {
		t.Fatalf("accessor message: %q", got)
	}
}

func TestStrictEqualNumbers(t *testing.T) {
	vm, _ := harnessVM(t)
	if !strictEqual(vm, NumValue(0), NumValue(math.Copysign(0, -1))) || strictEqual(vm, NumValue(math.NaN()), NumValue(math.NaN())) {
		t.Fatal("=== on numbers")
	}
	// $assert.thrown compares constructors with ===, whatever they are.
	thrown := t262Member(t, vm, t262Global(t, vm, "$assert"), "thrown")
	obj := vm.NewObject()
	vm.DefineProp(obj, vm.Names.Constructor, NumValue(1), PropDefault)
	t262Call(t, vm, thrown, NumValue(1), UndefValue(), ObjValue(obj))
}
