package collections

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/builtins/iterator"
	"github.com/aperturerobotics/isojs/vm"
)

func TestMapLifecycleAndForEach(t *testing.T) {
	// Construct Map from initial entry pairs and verify SameValueZero key semantics.
	m := newVM(t)

	entries := m.NewArray([]vm.Value{
		m.NewArray([]vm.Value{m.StrVal("a"), vm.NumVal(1)}),
		m.NewArray([]vm.Value{vm.NumVal(math.Copysign(0, -1)), m.StrVal("zero")}),
		m.NewArray([]vm.Value{vm.NumVal(math.NaN()), m.StrVal("nan")}),
	})
	mp, err := m.Construct(m.GetGlobal("Map"), []vm.Value{entries})
	if err != nil {
		t.Fatalf("new Map failed: %v", err)
	}

	// Verify get/has for +0 and NaN, plus getOrInsert and getOrInsertComputed.
	getFn := m.GetObj(mp.Obj(), m.Atoms.Intern("get"))
	gotZero, err := m.Invoke(getFn, mp, []vm.Value{vm.NumVal(0)})
	if err != nil || m.Text(gotZero.Str()) != "zero" {
		t.Fatalf("get(+0) = %v, %v", gotZero, err)
	}
	gotNaN, err := m.Invoke(getFn, mp, []vm.Value{vm.NumVal(math.NaN())})
	if err != nil || m.Text(gotNaN.Str()) != "nan" {
		t.Fatalf("get(NaN) = %v, %v", gotNaN, err)
	}

	goiFn := m.GetObj(mp.Obj(), m.Atoms.Intern("getOrInsert"))
	v, err := m.Invoke(goiFn, mp, []vm.Value{m.StrVal("b"), vm.NumVal(2)})
	if err != nil || v.Num != 2 {
		t.Fatalf("getOrInsert = %v, %v", v, err)
	}

	// Verify forEach visits entries appended during iteration.
	var visited []string
	setFn := m.GetObj(mp.Obj(), m.Atoms.Intern("set"))
	forEachFn := m.GetObj(mp.Obj(), m.Atoms.Intern("forEach"))
	cb := m.NativeFunction("cb", 3, func(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		// Record visited key and append a late entry on the first visit.
		k, _ := m.ToString(args[1])
		visited = append(visited, k)
		if k == "a" {
			_, _ = m.Invoke(setFn, mp, []vm.Value{m.StrVal("late"), vm.NumVal(99)})
		}
		return vm.Undef(), nil
	}, vm.Undef())
	if _, err := m.Invoke(forEachFn, mp, []vm.Value{cb}); err != nil {
		t.Fatalf("forEach failed: %v", err)
	}
	if len(visited) != 5 || visited[4] != "late" {
		t.Fatalf("visited = %v, expected late entry", visited)
	}
}

func TestPromiseCombinatorsAndChaining(t *testing.T) {
	// Verify Promise.withResolvers, then/catch/finally, and Promise.all/allSettled/any/race.
	m := newVM(t)

	pCtor := m.GetGlobal("Promise")
	withRes := m.GetObj(pCtor.Obj(), m.Atoms.Intern("withResolvers"))
	bag, err := m.Invoke(withRes, pCtor, nil)
	if err != nil {
		t.Fatalf("withResolvers failed: %v", err)
	}
	p := m.GetObj(bag.Obj(), m.Atoms.Intern("promise"))
	resolve := m.GetObj(bag.Obj(), m.Atoms.Intern("resolve"))

	// Chain then + finally and resolve the promise.
	finallyRan := false
	thenFn := m.GetObj(p.Obj(), m.Atoms.Intern("then"))
	derived, err := m.Invoke(thenFn, p, []vm.Value{
		m.NativeFunction("", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
			return vm.NumVal(args[0].Num * 2), nil
		}, vm.Undef()),
	})
	if err != nil {
		t.Fatalf("then failed: %v", err)
	}

	// Attach finally handler and resolve the root promise.
	finFn := m.GetObj(derived.Obj(), m.Atoms.Intern("finally"))
	finalP, err := m.Invoke(finFn, derived, []vm.Value{
		m.NativeFunction("", 0, func(_ *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
			finallyRan = true
			return vm.Undef(), nil
		}, vm.Undef()),
	})
	if err != nil {
		t.Fatalf("finally failed: %v", err)
	}
	if _, err := m.Invoke(resolve, vm.Undef(), []vm.Value{vm.NumVal(21)}); err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	if err := m.RunJobs(); err != nil {
		t.Fatalf("RunJobs failed: %v", err)
	}
	if !finallyRan || m.Obj(finalP.Obj()).Promise().Value.Num != 42 {
		t.Fatalf("finalP = %v, finallyRan = %v", m.Obj(finalP.Obj()).Promise().Value, finallyRan)
	}

	// Verify Promise.all resolves with ordered array of values.
	allFn := m.GetObj(pCtor.Obj(), m.Atoms.Intern("all"))
	allP, err := m.Invoke(allFn, pCtor, []vm.Value{
		m.NewArray([]vm.Value{vm.NumVal(10), finalP}),
	})
	if err != nil {
		t.Fatalf("Promise.all failed: %v", err)
	}
	if err := m.RunJobs(); err != nil {
		t.Fatalf("RunJobs failed: %v", err)
	}
	arr := m.Obj(m.Obj(allP.Obj()).Promise().Value.Obj()).Items
	if len(arr) != 2 || arr[0].Num != 10 || arr[1].Num != 42 {
		t.Fatalf("Promise.all result = %v", arr)
	}

	// Verify Promise.resolve is rejected as a callback handler (FlagNotCallback).
	resolveStatic := m.GetObj(pCtor.Obj(), m.Atoms.Intern("resolve"))
	if _, err := m.Invoke(thenFn, p, []vm.Value{resolveStatic}); err == nil {
		t.Fatal("expected TypeError when passing Promise.resolve directly as then handler")
	}
}

func newVM(t *testing.T) *vm.VM {
	t.Helper()
	m := vm.NewDefault()
	Setup(m)
	iterator.Setup(m)
	return m
}

func call(t *testing.T, m *vm.VM, recv vm.Value, name string, args ...vm.Value) vm.Value {
	t.Helper()
	return callKey(t, m, recv, m.Atoms.Intern(name), args...)
}

// callKey invokes the method under key on recv, failing the test on a throw.
func callKey(t *testing.T, m *vm.VM, recv vm.Value, key vm.Atom, args ...vm.Value) vm.Value {
	t.Helper()
	v, err := m.Invoke(m.GetObj(recv.Obj(), key), recv, args)
	if err != nil {
		t.Fatalf("%s: %v", m.Atoms.Text(key), err)
	}
	return v
}

func newObj(t *testing.T, m *vm.VM, ctor string, args ...vm.Value) vm.Value {
	t.Helper()
	v, err := m.Construct(m.GetGlobal(ctor), args)
	if err != nil {
		t.Fatalf("new %s: %v", ctor, err)
	}
	return v
}

func fn(m *vm.VM, f func(args []vm.Value) (vm.Value, error)) vm.Value {
	return m.NativeFunction("", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return f(args)
	}, vm.Undef())
}

func errName(m *vm.VM, v vm.Value) string {
	if v.Kind != vm.KindObj {
		return ""
	}
	return m.Text(m.GetObj(v.Obj(), m.Atoms.Intern("name")).Str())
}

func errMessage(m *vm.VM, v vm.Value) string {
	if v.Kind != vm.KindObj {
		return ""
	}
	return m.Text(m.GetObj(v.Obj(), m.Atoms.Intern("message")).Str())
}

// settle drains the job queue and returns the promise's status and value.
func settle(t *testing.T, m *vm.VM, p vm.Value) (vm.PromiseStatus, vm.Value) {
	t.Helper()
	if err := m.RunJobs(); err != nil {
		t.Fatalf("RunJobs: %v", err)
	}
	o := m.Obj(p.Obj())
	if o == nil || o.Promise() == nil {
		t.Fatalf("%v is not a promise", p)
	}
	return o.Promise().Status, o.Promise().Value
}

func TestMapGetOrInsertComputed(t *testing.T) {
	m := newVM(t)
	mp := newObj(t, m, "Map")
	calls := 0
	cb := fn(m, func(args []vm.Value) (vm.Value, error) {
		calls++
		s, _ := m.ToString(args[0])
		return m.StrVal(s + "!"), nil
	})
	if v := call(t, m, mp, "getOrInsertComputed", m.StrVal("k"), cb); m.Text(v.Str()) != "k!" || calls != 1 {
		t.Fatalf("first getOrInsertComputed = %v, calls=%d", v, calls)
	}
	if v := call(t, m, mp, "getOrInsertComputed", m.StrVal("k"), cb); m.Text(v.Str()) != "k!" || calls != 1 {
		t.Fatalf("second getOrInsertComputed = %v, calls=%d", v, calls)
	}
	if v := call(t, m, mp, "getOrInsert", m.StrVal("k"), vm.NumVal(1)); m.Text(v.Str()) != "k!" {
		t.Fatalf("getOrInsert existing = %v", v)
	}
	if _, err := m.CallMethod(mp, "getOrInsertComputed", m.StrVal("x"), vm.NumVal(1)); err == nil {
		t.Fatal("non-callable callback should throw")
	}
	boom := fn(m, func([]vm.Value) (vm.Value, error) { return vm.Undef(), m.ThrowTypeError("boom") })
	if _, err := m.CallMethod(mp, "getOrInsertComputed", m.StrVal("y"), boom); err == nil {
		t.Fatal("callback error should propagate")
	}
	if call(t, m, mp, "has", m.StrVal("y")).Bool {
		t.Fatal("failed computation must not insert")
	}
}

func TestPromiseConstructor(t *testing.T) {
	m := newVM(t)

	p := newObj(t, m, "Promise", fn(m, func(args []vm.Value) (vm.Value, error) {
		_, err := m.Invoke(args[0], vm.Undef(), []vm.Value{vm.NumVal(1)})
		return vm.Undef(), err
	}))
	if st, v := settle(t, m, p); st != vm.PromiseFulfilled || v.Num != 1 {
		t.Fatalf("resolved executor = %v, %v", st, v)
	}

	rejected := newObj(t, m, "Promise", fn(m, func(args []vm.Value) (vm.Value, error) {
		_, err := m.Invoke(args[1], vm.Undef(), []vm.Value{m.StrVal("no")})
		return vm.Undef(), err
	}))
	if st, v := settle(t, m, rejected); st != vm.PromiseRejected || m.Text(v.Str()) != "no" {
		t.Fatalf("rejected executor = %v, %v", st, v)
	}

	throwing := newObj(t, m, "Promise", fn(m, func([]vm.Value) (vm.Value, error) {
		return vm.Undef(), m.ThrowTypeError("executor failed")
	}))
	if st, v := settle(t, m, throwing); st != vm.PromiseRejected || errMessage(m, v) != "executor failed" {
		t.Fatalf("throwing executor = %v, %v", st, v)
	}

	_, err := m.Construct(m.GetGlobal("Promise"), []vm.Value{vm.NumVal(1)})
	if err == nil || !strings.Contains(err.Error(), "expects an executor") {
		t.Fatalf("non-function executor = %v", err)
	}
	// Built-ins flagged as unsupported callbacks get a specific message.
	resolveStatic := m.GetObj(m.GetGlobal("Promise").Obj(), m.Atoms.Intern("resolve"))
	_, err = m.Construct(m.GetGlobal("Promise"), []vm.Value{resolveStatic})
	if err == nil || !strings.Contains(err.Error(), "cannot use this callable") {
		t.Fatalf("unsupported executor = %v", err)
	}
}

func TestPromiseStatics(t *testing.T) {
	m := newVM(t)
	ctor := m.GetGlobal("Promise")

	res := call(t, m, ctor, "resolve", vm.NumVal(3))
	if st, v := settle(t, m, res); st != vm.PromiseFulfilled || v.Num != 3 {
		t.Fatalf("Promise.resolve(3) = %v, %v", st, v)
	}
	if again := call(t, m, ctor, "resolve", res); again.Obj() != res.Obj() {
		t.Fatal("Promise.resolve(promise) should return the same promise")
	}
	rej := call(t, m, ctor, "reject", m.StrVal("why"))
	if st, v := settle(t, m, rej); st != vm.PromiseRejected || m.Text(v.Str()) != "why" {
		t.Fatalf("Promise.reject = %v, %v", st, v)
	}

	var gotArgs []vm.Value
	tried := call(t, m, ctor, "try", fn(m, func(args []vm.Value) (vm.Value, error) {
		gotArgs = args
		return vm.NumVal(args[0].Num + args[1].Num), nil
	}), vm.NumVal(2), vm.NumVal(3))
	if st, v := settle(t, m, tried); st != vm.PromiseFulfilled || v.Num != 5 || len(gotArgs) != 2 {
		t.Fatalf("Promise.try = %v, %v, args=%v", st, v, gotArgs)
	}
	noArgs := call(t, m, ctor, "try", fn(m, func(args []vm.Value) (vm.Value, error) {
		return vm.NumVal(float64(len(args))), nil
	}))
	if _, v := settle(t, m, noArgs); v.Num != 0 {
		t.Fatalf("Promise.try without extra args passed %v args", v.Num)
	}
	// Returned promises are adopted.
	adopted := call(t, m, ctor, "try", fn(m, func([]vm.Value) (vm.Value, error) { return res, nil }))
	if st, v := settle(t, m, adopted); st != vm.PromiseFulfilled || v.Num != 3 {
		t.Fatalf("Promise.try adopting = %v, %v", st, v)
	}
	failed := call(t, m, ctor, "try", fn(m, func([]vm.Value) (vm.Value, error) {
		return vm.Undef(), m.ThrowTypeError("try failed")
	}))
	if st, v := settle(t, m, failed); st != vm.PromiseRejected || errMessage(m, v) != "try failed" {
		t.Fatalf("Promise.try throwing = %v, %v", st, v)
	}
	notFn := call(t, m, ctor, "try", vm.NumVal(1))
	if st, v := settle(t, m, notFn); st != vm.PromiseRejected || errName(m, v) != "TypeError" || !strings.Contains(errMessage(m, v), "received a number") {
		t.Fatalf("Promise.try(1) = %v, %v", st, v)
	}
}

func TestPromiseCatch(t *testing.T) {
	m := newVM(t)
	ctor := m.GetGlobal("Promise")

	rej := call(t, m, ctor, "reject", vm.NumVal(1))
	caught := call(t, m, rej, "catch", fn(m, func(args []vm.Value) (vm.Value, error) {
		return vm.NumVal(args[0].Num + 10), nil
	}))
	if st, v := settle(t, m, caught); st != vm.PromiseFulfilled || v.Num != 11 {
		t.Fatalf("catch recovery = %v, %v", st, v)
	}

	// catch passes fulfillment through untouched.
	called := false
	ok := call(t, m, call(t, m, ctor, "resolve", vm.NumVal(2)), "catch", fn(m, func([]vm.Value) (vm.Value, error) {
		called = true
		return vm.Undef(), nil
	}))
	if st, v := settle(t, m, ok); st != vm.PromiseFulfilled || v.Num != 2 || called {
		t.Fatalf("catch on fulfilled = %v, %v, called=%v", st, v, called)
	}

	// A non-callable handler forwards the rejection.
	fwd := call(t, m, call(t, m, ctor, "reject", m.StrVal("r")), "catch", vm.NumVal(0))
	if st, v := settle(t, m, fwd); st != vm.PromiseRejected || m.Text(v.Str()) != "r" {
		t.Fatalf("catch(non-callable) = %v, %v", st, v)
	}

	// A throwing handler rejects the derived promise.
	rethrown := call(t, m, rej, "catch", fn(m, func([]vm.Value) (vm.Value, error) {
		return vm.Undef(), m.ThrowTypeError("handler failed")
	}))
	if st, v := settle(t, m, rethrown); st != vm.PromiseRejected || errMessage(m, v) != "handler failed" {
		t.Fatalf("throwing catch = %v, %v", st, v)
	}

	unsupported := m.GetObj(ctor.Obj(), m.Atoms.Intern("reject"))
	if _, err := m.CallMethod(rej, "catch", unsupported); err == nil {
		t.Fatal("catch with unsupported callable should throw")
	}
	for _, name := range []string{"then", "catch", "finally"} {
		f := m.GetObj(rej.Obj(), m.Atoms.Intern(name))
		if _, err := m.Invoke(f, vm.ObjVal(m.NewPlain()), nil); err == nil {
			t.Errorf("%s on non-promise should throw", name)
		}
	}

	// finally with a non-callable argument passes the result through.
	fin := call(t, m, call(t, m, ctor, "resolve", vm.NumVal(9)), "finally", vm.Undef())
	if st, v := settle(t, m, fin); st != vm.PromiseFulfilled || v.Num != 9 {
		t.Fatalf("finally(undefined) = %v, %v", st, v)
	}
}

func TestPromiseCombinators(t *testing.T) {
	m := newVM(t)
	ctor := m.GetGlobal("Promise")
	resolved := func(n float64) vm.Value { return call(t, m, ctor, "resolve", vm.NumVal(n)) }
	rejected := func(s string) vm.Value { return call(t, m, ctor, "reject", m.StrVal(s)) }
	pending := func() vm.Value {
		return newObj(t, m, "Promise", fn(m, func([]vm.Value) (vm.Value, error) { return vm.Undef(), nil }))
	}
	list := func(items ...vm.Value) vm.Value { return m.NewArray(items) }
	comb := func(name string, arg vm.Value) (vm.PromiseStatus, vm.Value) {
		return settle(t, m, call(t, m, ctor, name, arg))
	}
	nums := func(v vm.Value) []float64 {
		var out []float64
		for _, it := range m.Obj(v.Obj()).Items {
			out = append(out, it.Num)
		}
		return out
	}

	t.Run("all", func(t *testing.T) {
		if st, v := comb("all", list(resolved(1), vm.NumVal(2), resolved(3))); st != vm.PromiseFulfilled || !slices.Equal(nums(v), []float64{1, 2, 3}) {
			t.Fatalf("all = %v, %v", st, v)
		}
		if st, v := comb("all", list(resolved(1), rejected("bad"), pending())); st != vm.PromiseRejected || m.Text(v.Str()) != "bad" {
			t.Fatalf("all with rejection = %v, %v", st, v)
		}
		if st, v := comb("all", list()); st != vm.PromiseFulfilled || len(m.Obj(v.Obj()).Items) != 0 {
			t.Fatalf("all([]) = %v, %v", st, v)
		}
		if st, _ := comb("all", list(resolved(1), pending())); st != vm.PromisePending {
			t.Fatal("all with a pending input should stay pending")
		}
	})

	t.Run("race", func(t *testing.T) {
		if st, v := comb("race", list(pending(), resolved(7), resolved(8))); st != vm.PromiseFulfilled || v.Num != 7 {
			t.Fatalf("race = %v, %v", st, v)
		}
		if st, v := comb("race", list(pending(), rejected("first"), resolved(1))); st != vm.PromiseRejected || m.Text(v.Str()) != "first" {
			t.Fatalf("race rejection = %v, %v", st, v)
		}
		if st, v := comb("race", list()); st != vm.PromiseRejected || !strings.Contains(errMessage(m, v), "would never settle") {
			t.Fatal("race([]) should reject as psychoscript's does")
		}
	})

	t.Run("allSettled", func(t *testing.T) {
		st, v := comb("allSettled", list(resolved(1), rejected("no")))
		if st != vm.PromiseFulfilled {
			t.Fatalf("allSettled status = %v", st)
		}
		items := m.Obj(v.Obj()).Items
		get := func(o vm.Value, k string) vm.Value { return m.GetObj(o.Obj(), m.Atoms.Intern(k)) }
		if len(items) != 2 ||
			m.Text(get(items[0], "status").Str()) != "fulfilled" || get(items[0], "value").Num != 1 ||
			m.Text(get(items[1], "status").Str()) != "rejected" || m.Text(get(items[1], "reason").Str()) != "no" {
			t.Fatalf("allSettled = %v", items)
		}
		if st, v := comb("allSettled", list()); st != vm.PromiseFulfilled || len(m.Obj(v.Obj()).Items) != 0 {
			t.Fatalf("allSettled([]) = %v, %v", st, v)
		}
	})

	t.Run("any", func(t *testing.T) {
		if st, v := comb("any", list(rejected("a"), resolved(4), resolved(5))); st != vm.PromiseFulfilled || v.Num != 4 {
			t.Fatalf("any = %v, %v", st, v)
		}
		st, v := comb("any", list(rejected("a"), rejected("b")))
		if st != vm.PromiseRejected || errName(m, v) != "AggregateError" {
			t.Fatalf("any all rejected = %v, %v", st, v)
		}
		errs := m.Obj(m.GetObj(v.Obj(), m.Atoms.Intern("errors")).Obj()).Items
		if len(errs) != 2 || m.Text(errs[0].Str()) != "a" || m.Text(errs[1].Str()) != "b" {
			t.Fatalf("AggregateError.errors = %v", errs)
		}
		if st, v := comb("any", list()); st != vm.PromiseRejected || errName(m, v) != "AggregateError" {
			t.Fatalf("any([]) = %v, %v", st, v)
		}
	})

	t.Run("iterables", func(t *testing.T) {
		// Strings, Sets, and Maps are accepted as iterables.
		if st, v := comb("all", m.StrVal("ab")); st != vm.PromiseFulfilled || len(m.Obj(v.Obj()).Items) != 2 {
			t.Fatalf("all(string) = %v, %v", st, v)
		}
		set := newObj(t, m, "Set", list(vm.NumVal(1), vm.NumVal(2)))
		if st, v := comb("all", set); st != vm.PromiseFulfilled || !slices.Equal(nums(v), []float64{1, 2}) {
			t.Fatalf("all(set) = %v, %v", st, v)
		}
		mp := newObj(t, m, "Map", list(list(vm.NumVal(1), vm.NumVal(2))))
		if st, v := comb("race", mp); st != vm.PromiseFulfilled || !m.IsArray(v) {
			t.Fatalf("race(map) = %v, %v", st, v)
		}
		// Non-iterables reject with a TypeError naming the combinator.
		for _, name := range []string{"all", "allSettled", "any", "race"} {
			st, v := comb(name, vm.NumVal(1))
			if st != vm.PromiseRejected || errName(m, v) != "TypeError" || !strings.Contains(errMessage(m, v), "Promise."+name+" ") {
				t.Errorf("%s(1) = %v, %q", name, st, errMessage(m, v))
			}
		}
	})
}

func TestStringKeysCompareByContent(t *testing.T) {
	// Separately allocated strings with equal text must be the same key (SameValueZero).
	m := newVM(t)
	mp := newObj(t, m, "Map")
	call(t, m, mp, "set", m.StrVal("key"), vm.NumVal(1))
	if v := call(t, m, mp, "get", m.StrVal("key")); v.Num != 1 {
		t.Fatalf("get with equal string = %v", v)
	}
	call(t, m, mp, "set", m.StrVal("key"), vm.NumVal(2))
	if size, _ := m.Get(mp.Obj(), m.Atoms.Intern("size")); size.Num != 1 {
		t.Fatalf("size after overwrite = %v, want 1", size.Num)
	}
	s := newObj(t, m, "Set", m.NewArray([]vm.Value{m.StrVal("x"), m.StrVal("x")}))
	if !call(t, m, s, "has", m.StrVal("x")).Bool || m.Obj(s.Obj()).Table().Len() != 1 {
		t.Fatal("Set should deduplicate equal strings")
	}
}
