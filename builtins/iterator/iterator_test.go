package iterator_test

import (
	"math"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/builtins/array"
	"github.com/aperturerobotics/isojs/builtins/iterator"
	strbuiltin "github.com/aperturerobotics/isojs/builtins/string"
	"github.com/aperturerobotics/isojs/vm"
)

func setupVM() *vm.VM {
	// Initialize VM with Array, String, Iterator, and Iterator Helper
	// built-ins; Iterator.from reads a string's String.prototype method.
	v := vm.NewDefault()
	array.Setup(v)
	strbuiltin.Install(v)
	iterator.Setup(v)
	iterator.SetupHelpers(v)
	return v
}

func TestIteratorHelpersPipeline(t *testing.T) {
	// Chain Iterator.from -> drop -> filter -> map -> take -> toArray.
	v := setupVM()
	iterCtor := v.GetGlobal("Iterator")
	arr := v.NewArray([]vm.Value{
		vm.NumVal(1), vm.NumVal(2), vm.NumVal(3),
		vm.NumVal(4), vm.NumVal(5), vm.NumVal(6),
	})

	it, err := v.CallMethod(iterCtor, "from", arr)
	if err != nil {
		t.Fatalf("Iterator.from failed: %v", err)
	}
	it, err = v.CallMethod(it, "drop", vm.NumVal(1))
	if err != nil {
		t.Fatalf("drop failed: %v", err)
	}

	isEven := v.NativeFunction("isEven", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.BoolVal(int(args[0].Num)%2 == 0), nil
	}, vm.UndefVal())
	it, err = v.CallMethod(it, "filter", isEven)
	if err != nil {
		t.Fatalf("filter failed: %v", err)
	}

	timesTen := v.NativeFunction("x10", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.NumVal(args[0].Num * 10), nil
	}, vm.UndefVal())
	it, err = v.CallMethod(it, "map", timesTen)
	if err != nil {
		t.Fatalf("map failed: %v", err)
	}

	it, err = v.CallMethod(it, "take", vm.NumVal(2))
	if err != nil {
		t.Fatalf("take failed: %v", err)
	}
	res, err := v.CallMethod(it, "toArray")
	if err != nil {
		t.Fatalf("toArray failed: %v", err)
	}
	joined, _ := v.CallMethod(res, "join", v.StrVal(","))
	if v.Text(joined.Str()) != "20,40" {
		t.Fatalf("pipeline result = %q, want 20,40", v.Text(joined.Str()))
	}
}

func TestIteratorFlatMapReduceAndEarlyClose(t *testing.T) {
	// Test flatMap, reduce, find, and iterator.return() closing on early termination.
	v := setupVM()
	iterCtor := v.GetGlobal("Iterator")

	closed := false
	pos := 0
	custom := v.Plain(v.Realm.ObjectProto)
	v.Method(custom, "next", 0, func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		if pos >= 5 {
			return v.IterResult(vm.UndefVal(), true), nil
		}
		pos++
		return v.IterResult(vm.NumVal(float64(pos)), false), nil
	})
	v.Method(custom, "return", 0, func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		closed = true
		return v.IterResult(vm.UndefVal(), true), nil
	})

	wrapped, err := v.CallMethod(iterCtor, "from", vm.ObjVal(custom))
	if err != nil {
		t.Fatalf("Iterator.from custom failed: %v", err)
	}
	gt2 := v.NativeFunction("gt2", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.BoolVal(args[0].Num > 2), nil
	}, vm.UndefVal())
	found, err := v.CallMethod(wrapped, "find", gt2)
	if err != nil || found.Num != 3 {
		t.Fatalf("find(>2) = %v, %v; want 3", found, err)
	}
	if !closed {
		t.Fatalf("expected custom iterator.return() to be called on find short-circuit")
	}

	// Test flatMap + reduce on string iterator.
	strIt, err := v.CallMethod(iterCtor, "from", v.StrVal("ab"))
	if err != nil {
		t.Fatalf("Iterator.from string failed: %v", err)
	}
	dup := v.NativeFunction("dup", 1, func(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return v.NewArray([]vm.Value{args[0], args[0]}), nil
	}, vm.UndefVal())
	fm, err := v.CallMethod(strIt, "flatMap", dup)
	if err != nil {
		t.Fatalf("flatMap failed: %v", err)
	}
	concatFn := v.NativeFunction("cat", 2, func(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return v.StrVal(v.Text(args[0].Str()) + v.Text(args[1].Str())), nil
	}, vm.UndefVal())
	reduced, err := v.CallMethod(fm, "reduce", concatFn, v.StrVal(""))
	if err != nil || v.Text(reduced.Str()) != "aabb" {
		t.Fatalf("flatMap+reduce = %v, %v; want aabb", reduced, err)
	}
}

func TestExoticIterBytes(t *testing.T) {
	// Verify ExoticIter iterates over a Bytes object for keys, values, and entries.
	v := setupVM()
	b := v.NewBytes([]byte{10, 20, 30}, false)
	it := iterator.ExoticIter(v, b.Obj(), vm.IterEntries)
	arr, err := v.CallMethod(it, "toArray")
	if err != nil {
		t.Fatalf("ExoticIter toArray failed: %v", err)
	}
	joined, _ := v.CallMethod(arr, "join", v.StrVal("|"))
	if v.Text(joined.Str()) != "0,10|1,20|2,30" {
		t.Fatalf("ExoticIter entries = %q, want 0,10|1,20|2,30", v.Text(joined.Str()))
	}
}

// ---------- helpers ----------

type mockIter struct {
	vals    []vm.Value
	pos     int
	closed  int
	nextErr bool
	retMode string // "", "throw", "prim", "noncallable", "none"
	obj     vm.Value
}

// newMock builds an iterator object inheriting from Iterator.prototype.
func newMock(v *vm.VM, vals ...vm.Value) *mockIter {
	m := &mockIter{vals: vals}
	o := v.Plain(v.Realm.IterProto)
	v.Method(o, "next", 0, func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		if m.nextErr {
			return vm.UndefVal(), v.ThrowTypeError("next boom")
		}
		if m.pos >= len(m.vals) {
			return v.IterResult(vm.UndefVal(), true), nil
		}
		m.pos++
		return v.IterResult(m.vals[m.pos-1], false), nil
	})
	v.Method(o, "return", 0, func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		m.closed++
		switch m.retMode {
		case "throw":
			return vm.UndefVal(), v.ThrowTypeError("return boom")
		case "prim":
			return vm.NumVal(1), nil
		}
		return v.IterResult(vm.UndefVal(), true), nil
	})
	m.obj = vm.ObjVal(o)
	return m
}

func nums(vals ...float64) []vm.Value {
	out := make([]vm.Value, len(vals))
	for i, n := range vals {
		out[i] = vm.NumVal(n)
	}
	return out
}

func native(v *vm.VM, f func(args []vm.Value) (vm.Value, error)) vm.Value {
	return v.NativeFunction("cb", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return f(args)
	}, vm.UndefVal())
}

func mustCall(t *testing.T, v *vm.VM, recv vm.Value, name string, args ...vm.Value) vm.Value {
	t.Helper()
	r, err := v.CallMethod(recv, name, args...)
	if err != nil {
		t.Fatalf("%s failed: %v", name, err)
	}
	return r
}

func expectErr(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q", substr)
	}
	if !strings.Contains(err.Error(), substr) {
		t.Fatalf("error %q does not contain %q", err.Error(), substr)
	}
}

// collect drains an iterator via toArray and renders it with "," separators.
func collect(t *testing.T, v *vm.VM, it vm.Value) string {
	t.Helper()
	arr := mustCall(t, v, it, "toArray")
	j := mustCall(t, v, arr, "join", v.StrVal(","))
	return v.Text(j.Str())
}

func step(t *testing.T, v *vm.VM, it vm.Value) (vm.Value, bool) {
	t.Helper()
	res := mustCall(t, v, it, "next")
	done, _ := v.Get(res.Obj(), v.Names.Done)
	val, _ := v.Get(res.Obj(), v.Names.Value)
	return val, done.Bool
}

func iterProtoFn(t *testing.T, v *vm.VM, name string) vm.Value {
	t.Helper()
	f, err := v.Get(v.Realm.IterProto, v.Atoms.Intern(name))
	if err != nil || !v.IsCallable(f) {
		t.Fatalf("Iterator.prototype.%s missing", name)
	}
	return f
}

func throwingNum(v *vm.VM) vm.Value {
	o := v.Plain(v.Realm.ObjectProto)
	v.Method(o, "valueOf", 0, func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.UndefVal(), v.ThrowTypeError("valueOf boom")
	})
	return vm.ObjVal(o)
}

// ---------- exotic iterators ----------

func TestExoticIterArraysAndSticky(t *testing.T) {
	v := setupVM()
	arr := v.NewArray([]vm.Value{v.StrVal("a"), vm.UninitVal(), v.StrVal("c")})
	if got := collect(t, v, iterator.ExoticIter(v, arr.Obj(), vm.IterKeys)); got != "0,1,2" {
		t.Fatalf("keys = %q", got)
	}
	vals := mustCall(t, v, iterator.ExoticIter(v, arr.Obj(), vm.IterValues), "toArray")
	if items := v.Obj(vals.Obj()).Items; len(items) != 3 || !items[1].IsUndef() {
		t.Fatalf("values should map holes to undefined: %v", items)
	}
	if got := collect(t, v, iterator.ExoticIter(v, arr.Obj(), vm.IterEntries)); got != "0,a,1,,2,c" {
		t.Fatalf("entries = %q", got)
	}

	// Once exhausted, an array iterator stays done even if the array grows.
	it := iterator.ExoticIter(v, arr.Obj(), vm.IterValues)
	for i := 0; i < 3; i++ {
		step(t, v, it)
	}
	if _, done := step(t, v, it); !done {
		t.Fatalf("expected done after 3 elements")
	}
	mustCall(t, v, arr, "push", v.StrVal("d"))
	if _, done := step(t, v, it); !done {
		t.Fatalf("exhausted array iterator resumed after push")
	}

	// Same for a byte view whose backing data grows.
	data := []byte{1}
	b := v.NewBytes(data, false)
	bit := iterator.ExoticIter(v, b.Obj(), vm.IterValues)
	if val, done := step(t, v, bit); done || val.Num != 1 {
		t.Fatalf("bytes first step = %v %v", val, done)
	}
	if _, done := step(t, v, bit); !done {
		t.Fatalf("bytes should be exhausted")
	}
	if _, done := step(t, v, bit); !done {
		t.Fatalf("bytes iterator should stay exhausted")
	}

	// Iterator over a non-array, non-bytes target is immediately done.
	plain := v.Plain(v.Realm.ObjectProto)
	if _, done := step(t, v, iterator.ExoticIter(v, plain, vm.IterValues)); !done {
		t.Fatalf("plain-object exotic iter should be done")
	}

	// %Iterator.prototype%.next rejects other receivers; @@iterator returns this.
	next := iterProtoFn(t, v, "next")
	for _, recv := range []vm.Value{vm.NumVal(1), vm.ObjVal(v.Plain(v.Realm.ObjectProto))} {
		_, err := v.Invoke(next, recv, nil)
		expectErr(t, err, "Iterator.prototype.next called on incompatible receiver")
	}
	self, err := v.Get(v.Realm.IterProto, vm.SymIterator)
	if err != nil {
		t.Fatal(err)
	}
	r, err := v.Invoke(self, it, nil)
	if err != nil || r.Obj() != it.Obj() {
		t.Fatalf("@@iterator should return this")
	}
}

// ---------- constructor and from ----------

func TestIteratorCtorAndFrom(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Iterator")
	_, err := v.Invoke(ctor, vm.UninitVal(), nil)
	expectErr(t, err, "abstract")
	_, err = v.Invoke(ctor, vm.UndefVal(), nil)
	expectErr(t, err, "requires 'new'")

	// Strings, arrays, byte views.
	if got := collect(t, v, mustCall(t, v, ctor, "from", v.StrVal("a\U0001F600"))); got != "a,\U0001F600" {
		t.Fatalf("from(string) = %q", got)
	}
	arr := v.NewArray(nums(1, 2))
	if got := collect(t, v, mustCall(t, v, ctor, "from", arr)); got != "1,2" {
		t.Fatalf("from(array) = %q", got)
	}
	b := v.NewBytes([]byte{9, 8}, false)
	if got := collect(t, v, mustCall(t, v, ctor, "from", b)); got != "9,8" {
		t.Fatalf("from(bytes) = %q", got)
	}

	// Primitive non-strings are rejected.
	for _, bad := range []vm.Value{vm.NumVal(1), vm.UndefVal(), vm.NullVal()} {
		_, err := v.CallMethod(ctor, "from", bad)
		expectErr(t, err, "Iterator.from expects an iterable or iterator, received")
	}

	// Already-inheriting iterators are returned as-is.
	m := newMock(v, nums(1)...)
	if r := mustCall(t, v, ctor, "from", m.obj); r.Obj() != m.obj.Obj() {
		t.Fatalf("from(iterator) should return the same object")
	}

	// Custom @@iterator returning a plain (non-inheriting) iterator gets wrapped.
	src := newMock(v, nums(5, 6)...)
	plainIter := v.Plain(v.Realm.ObjectProto)
	v.Define(plainIter, v.Names.Next, mustGet(t, v, src.obj.Obj(), "next"))
	v.Define(plainIter, v.Names.Return, mustGet(t, v, src.obj.Obj(), "return"))
	iterable := v.Plain(v.Realm.ObjectProto)
	symMethod(v, iterable, func(_ *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.ObjVal(plainIter), nil
	})
	w := mustCall(t, v, ctor, "from", vm.ObjVal(iterable))
	if w.Obj() == plainIter {
		t.Fatalf("expected a wrapper")
	}
	if val, done := step(t, v, w); done || val.Num != 5 {
		t.Fatalf("wrapper first step = %v %v", val, done)
	}
	ret := mustCall(t, v, w, "return")
	if d, _ := v.Get(ret.Obj(), v.Names.Done); !d.Bool || src.closed != 1 {
		t.Fatalf("wrapper return: done=%v closed=%d", d.Bool, src.closed)
	}
	if _, done := step(t, v, w); !done {
		t.Fatalf("wrapper should be done after return")
	}
	mustCall(t, v, w, "return") // already done
	if src.closed != 1 {
		t.Fatalf("second return should not close again")
	}

	// Raw iterator object without @@iterator is wrapped directly.
	raw := v.Plain(v.Realm.ObjectProto)
	v.Define(raw, v.Names.Next, mustGet(t, v, newMock(v, nums(7)...).obj.Obj(), "next"))
	if got := collect(t, v, mustCall(t, v, ctor, "from", vm.ObjVal(raw))); got != "7" {
		t.Fatalf("from(raw) = %q", got)
	}

	// @@iterator errors.
	nonCallable := v.Plain(v.Realm.ObjectProto)
	v.Define(nonCallable, vm.SymIterator, vm.NumVal(1))
	_, err = v.CallMethod(ctor, "from", vm.ObjVal(nonCallable))
	expectErr(t, err, "is not a function")

	throwing := v.Plain(v.Realm.ObjectProto)
	symMethod(v, throwing, func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.UndefVal(), v.ThrowTypeError("iter boom")
	})
	_, err = v.CallMethod(ctor, "from", vm.ObjVal(throwing))
	expectErr(t, err, "iter boom")

	primRet := v.Plain(v.Realm.ObjectProto)
	symMethod(v, primRet, func(_ *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.NumVal(3), nil
	})
	_, err = v.CallMethod(ctor, "from", vm.ObjVal(primRet))
	expectErr(t, err, "An iterator must be an object")

	// Getter for "next" that throws.
	badNext := v.Plain(v.Realm.ObjectProto)
	v.DefineGetter(badNext, v.Names.Next, v.NativeFunction("get", 0, func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.UndefVal(), v.ThrowTypeError("getter boom")
	}, vm.UndefVal()))
	_, err = v.CallMethod(ctor, "from", vm.ObjVal(badNext))
	expectErr(t, err, "getter boom")
}

func mustGet(t *testing.T, v *vm.VM, id vm.Id, name string) vm.Value {
	t.Helper()
	val, err := v.Get(id, v.Atoms.Intern(name))
	if err != nil {
		t.Fatal(err)
	}
	return val
}

// ---------- helper receivers ----------

func TestIteratorHelperReceiverErrors(t *testing.T) {
	v := setupVM()
	cb := native(v, func([]vm.Value) (vm.Value, error) { return vm.BoolVal(true), nil })
	for _, name := range []string{"map", "filter", "flatMap", "take", "drop"} {
		_, err := v.Invoke(iterProtoFn(t, v, name), vm.NumVal(1), []vm.Value{cb})
		expectErr(t, err, "An iterator must be an object")
	}
	for _, name := range []string{"toArray", "forEach", "some", "every", "find", "reduce"} {
		_, err := v.Invoke(iterProtoFn(t, v, name), vm.NumVal(1), []vm.Value{cb})
		expectErr(t, err, "An iterator must be an object")
	}

	// Helper next/return on non-helpers.
	m := newMock(v, nums(1)...)
	h := mustCall(t, v, m.obj, "map", cb)
	hp := v.Obj(h.Obj()).Proto
	for _, name := range []string{"next", "return"} {
		f := mustGet(t, v, hp, name)
		for _, recv := range []vm.Value{vm.NumVal(1), m.obj} {
			_, err := v.Invoke(f, recv, nil)
			expectErr(t, err, "%IteratorHelper%."+name+" called on incompatible receiver")
		}
	}

	// A non-callable callback fails after next is read and, as in
	// psychoscript, leaves the receiver open.
	for _, name := range []string{"map", "filter", "flatMap", "forEach", "some", "every", "find", "reduce"} {
		m := newMock(v, nums(1)...)
		_, err := v.CallMethod(m.obj, name, vm.NumVal(1))
		expectErr(t, err, "Iterator.prototype."+name+" expects a function callback.")
		if m.closed != 0 {
			t.Fatalf("%s: non-callable callback closed source (closed=%d)", name, m.closed)
		}
	}
}

// ---------- take / drop ----------

func TestIteratorTakeDropLimits(t *testing.T) {
	v := setupVM()

	for _, name := range []string{"take", "drop"} {
		for _, bad := range []vm.Value{vm.NumVal(math.NaN()), vm.NumVal(-1), vm.UndefVal(), v.StrVal("x")} {
			m := newMock(v, nums(1)...)
			_, err := v.CallMethod(m.obj, name, bad)
			expectErr(t, err, "Iterator.prototype."+name+" expects a non-negative count, received")
			if m.closed != 0 {
				t.Fatalf("%s(%v) should leave source open, as psychoscript does", name, bad)
			}
		}
		m := newMock(v, nums(1)...)
		_, err := v.CallMethod(m.obj, name, throwingNum(v))
		expectErr(t, err, "valueOf boom")
		if m.closed != 0 {
			t.Fatalf("%s: ToNumber error should leave source open", name)
		}
		// Values in (-1, 0) truncate to 0 and are accepted.
		m = newMock(v, nums(1, 2)...)
		h, err := v.CallMethod(m.obj, name, vm.NumVal(-0.5))
		if err != nil {
			t.Fatalf("%s(-0.5) should be accepted: %v", name, err)
		}
		want := map[string]string{"take": "", "drop": "1,2"}[name]
		if got := collect(t, v, h); got != want {
			t.Fatalf("%s(-0.5) = %q, want %q", name, got, want)
		}
	}

	// take(0) closes immediately; take(Infinity) drains; take beyond length.
	m := newMock(v, nums(1, 2, 3)...)
	if got := collect(t, v, mustCall(t, v, m.obj, "take", vm.NumVal(0))); got != "" || m.closed != 1 {
		t.Fatalf("take(0) = %q closed=%d", got, m.closed)
	}
	m = newMock(v, nums(1, 2, 3)...)
	if got := collect(t, v, mustCall(t, v, m.obj, "take", vm.NumVal(math.Inf(1)))); got != "1,2,3" {
		t.Fatalf("take(Inf) = %q", got)
	}
	m = newMock(v, nums(1, 2, 3)...)
	if got := collect(t, v, mustCall(t, v, m.obj, "take", vm.NumVal(2.9))); got != "1,2" || m.closed != 1 {
		t.Fatalf("take(2.9) = %q closed=%d", got, m.closed)
	}
	m = newMock(v, nums(1, 2, 3)...)
	if got := collect(t, v, mustCall(t, v, m.obj, "drop", vm.NumVal(10))); got != "" {
		t.Fatalf("drop(10) = %q", got)
	}
	m = newMock(v, nums(1)...)
	m.nextErr = true
	_, err := v.CallMethod(mustCall(t, v, m.obj, "drop", vm.NumVal(1)), "next")
	expectErr(t, err, "next boom")

	// take(0) with a throwing return propagates the error.
	m = newMock(v, nums(1)...)
	m.retMode = "throw"
	_, err = v.CallMethod(mustCall(t, v, m.obj, "take", vm.NumVal(0)), "next")
	expectErr(t, err, "return boom")
}

// ---------- lazy helpers ----------

func TestIteratorMapFilterCallbacks(t *testing.T) {
	v := setupVM()
	var idx []float64
	m := newMock(v, nums(5, 6, 7)...)
	mapped := mustCall(t, v, m.obj, "map", native(v, func(args []vm.Value) (vm.Value, error) {
		idx = append(idx, args[1].Num)
		return vm.NumVal(args[0].Num * 2), nil
	}))
	if got := collect(t, v, mapped); got != "10,12,14" || len(idx) != 3 || idx[2] != 2 {
		t.Fatalf("map = %q idx=%v", got, idx)
	}
	// Exhausted helper keeps reporting done.
	if _, done := step(t, v, mapped); !done {
		t.Fatalf("exhausted map helper should be done")
	}

	idx = nil
	m = newMock(v, nums(1, 2, 3, 4)...)
	filtered := mustCall(t, v, m.obj, "filter", native(v, func(args []vm.Value) (vm.Value, error) {
		idx = append(idx, args[1].Num)
		return vm.BoolVal(int(args[0].Num)%2 == 0), nil
	}))
	if got := collect(t, v, filtered); got != "2,4" || len(idx) != 4 {
		t.Fatalf("filter = %q idx=%v", got, idx)
	}

	// Callback errors close the source and finish the helper.
	boom := native(v, func([]vm.Value) (vm.Value, error) { return vm.UndefVal(), v.ThrowTypeError("cb boom") })
	for _, name := range []string{"map", "filter", "flatMap"} {
		m := newMock(v, nums(1, 2)...)
		h := mustCall(t, v, m.obj, name, boom)
		_, err := v.CallMethod(h, "next")
		expectErr(t, err, "cb boom")
		if m.closed != 1 {
			t.Fatalf("%s: callback error should close source", name)
		}
		if _, done := step(t, v, h); !done {
			t.Fatalf("%s: helper should be done after error", name)
		}
		// Underlying next error propagates without closing.
		m = newMock(v, nums(1)...)
		m.nextErr = true
		_, err = v.CallMethod(mustCall(t, v, m.obj, name, boom), "next")
		expectErr(t, err, "next boom")
	}

	// Closing a helper before it starts closes the source.
	m = newMock(v, nums(1)...)
	h := mustCall(t, v, m.obj, "map", boom)
	mustCall(t, v, h, "return")
	if m.closed != 1 {
		t.Fatalf("return() on fresh helper should close source")
	}
	m = newMock(v, nums(1)...)
	m.retMode = "throw"
	_, err := v.CallMethod(mustCall(t, v, m.obj, "map", boom), "return")
	expectErr(t, err, "return boom")
}

func TestIteratorFlatMap(t *testing.T) {
	v := setupVM()

	// Inner iterables may be arrays, byte views, and custom iterators; strings are rejected.
	inner := newMock(v, nums(100)...)
	m := newMock(v, nums(1, 2, 3)...)
	fm := mustCall(t, v, m.obj, "flatMap", native(v, func(args []vm.Value) (vm.Value, error) {
		switch args[0].Num {
		case 1:
			return v.NewArray(nums(10, 11)), nil
		case 2:
			return v.NewBytes([]byte{20}, false), nil
		default:
			return inner.obj, nil
		}
	}))
	if got := collect(t, v, fm); got != "10,11,20,100" {
		t.Fatalf("flatMap = %q", got)
	}

	for _, ret := range []vm.Value{v.StrVal("ab"), vm.NumVal(1)} {
		ret := ret
		m := newMock(v, nums(1)...)
		h := mustCall(t, v, m.obj, "flatMap", native(v, func([]vm.Value) (vm.Value, error) { return ret, nil }))
		_, err := v.CallMethod(h, "next")
		expectErr(t, err, "Iterator.prototype.flatMap expects an iterable or iterator, received")
		if m.closed != 1 {
			t.Fatalf("flatMap(non-object) should close source")
		}
	}

	// Inner next error closes outer.
	bad := newMock(v, nums(1)...)
	bad.nextErr = true
	m = newMock(v, nums(1)...)
	h := mustCall(t, v, m.obj, "flatMap", native(v, func([]vm.Value) (vm.Value, error) { return bad.obj, nil }))
	_, err := v.CallMethod(h, "next")
	expectErr(t, err, "next boom")
	if m.closed != 1 {
		t.Fatalf("inner error should close outer")
	}

	// return() while an inner iterator is active closes both.
	in2 := newMock(v, nums(1, 2)...)
	m = newMock(v, nums(1)...)
	h = mustCall(t, v, m.obj, "flatMap", native(v, func([]vm.Value) (vm.Value, error) { return in2.obj, nil }))
	step(t, v, h)
	mustCall(t, v, h, "return")
	if in2.closed != 1 || m.closed != 1 {
		t.Fatalf("return with active inner: inner=%d outer=%d", in2.closed, m.closed)
	}

	// Inner return throwing still closes the outer and propagates.
	in3 := newMock(v, nums(1, 2)...)
	in3.retMode = "throw"
	m = newMock(v, nums(1)...)
	h = mustCall(t, v, m.obj, "flatMap", native(v, func([]vm.Value) (vm.Value, error) { return in3.obj, nil }))
	step(t, v, h)
	_, err = v.CallMethod(h, "return")
	expectErr(t, err, "return boom")
	if m.closed != 1 {
		t.Fatalf("outer should be closed even if inner return throws")
	}
}

func TestIteratorHelperReentrancy(t *testing.T) {
	v := setupVM()
	for _, method := range []string{"next", "return"} {
		var h vm.Value
		var inner error
		m := newMock(v, nums(1)...)
		h = mustCall(t, v, m.obj, "map", native(v, func(args []vm.Value) (vm.Value, error) {
			_, inner = v.CallMethod(h, method)
			return args[0], nil
		}))
		step(t, v, h)
		expectErr(t, inner, "already running")
	}
}

// ---------- iterator protocol errors ----------

func TestIteratorProtocolErrors(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Iterator")

	mkRaw := func(next vm.Value) vm.Value {
		o := v.Plain(v.Realm.ObjectProto)
		v.Define(o, v.Names.Next, next)
		return mustCall(t, v, ctor, "from", vm.ObjVal(o))
	}
	_, err := v.CallMethod(mkRaw(vm.NumVal(1)), "next")
	expectErr(t, err, "is not a function")
	_, err = v.CallMethod(mkRaw(native(v, func([]vm.Value) (vm.Value, error) { return vm.NumVal(1), nil })), "next")
	expectErr(t, err, "Iterator next() result must be an object.")

	getterResult := func(field vm.Atom) vm.Value {
		return native(v, func([]vm.Value) (vm.Value, error) {
			r := v.Plain(v.Realm.ObjectProto)
			v.DefineGetter(r, field, v.NativeFunction("g", 0, func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
				return vm.UndefVal(), v.ThrowTypeError("field boom")
			}, vm.UndefVal()))
			return vm.ObjVal(r), nil
		})
	}
	_, err = v.CallMethod(mkRaw(getterResult(v.Names.Done)), "next")
	expectErr(t, err, "field boom")
	_, err = v.CallMethod(mkRaw(getterResult(v.Names.Value)), "next")
	expectErr(t, err, "field boom")

	// closeIter variants observed via find short-circuit.
	pred := native(v, func([]vm.Value) (vm.Value, error) { return vm.BoolVal(true), nil })
	m := newMock(v, nums(1)...)
	m.retMode = "prim"
	_, err = v.CallMethod(m.obj, "find", pred)
	expectErr(t, err, "Iterator return() result must be an object.")

	noRet := v.Plain(v.Realm.IterProto)
	v.Define(noRet, v.Names.Next, mustGet(t, v, newMock(v, nums(4)...).obj.Obj(), "next"))
	if r := mustCall(t, v, vm.ObjVal(noRet), "find", pred); r.Num != 4 {
		t.Fatalf("find without return = %v", r)
	}

	nonCallRet := v.Plain(v.Realm.IterProto)
	v.Define(nonCallRet, v.Names.Next, mustGet(t, v, newMock(v, nums(4)...).obj.Obj(), "next"))
	v.Define(nonCallRet, v.Names.Return, vm.NumVal(1))
	_, err = v.CallMethod(vm.ObjVal(nonCallRet), "find", pred)
	expectErr(t, err, "Iterator return must be a function.")

	retGetter := v.Plain(v.Realm.IterProto)
	v.Define(retGetter, v.Names.Next, mustGet(t, v, newMock(v, nums(4)...).obj.Obj(), "next"))
	v.DefineGetter(retGetter, v.Names.Return, v.NativeFunction("g", 0, func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.UndefVal(), v.ThrowTypeError("ret getter boom")
	}, vm.UndefVal()))
	_, err = v.CallMethod(vm.ObjVal(retGetter), "find", pred)
	expectErr(t, err, "ret getter boom")
}

// ---------- eager consumers ----------

func TestIteratorEagerConsumers(t *testing.T) {
	v := setupVM()
	gt := func(n float64) vm.Value {
		return native(v, func(args []vm.Value) (vm.Value, error) { return vm.BoolVal(args[0].Num > n), nil })
	}
	boom := native(v, func([]vm.Value) (vm.Value, error) { return vm.UndefVal(), v.ThrowTypeError("cb boom") })

	// some / every / find, both outcomes.
	cases := []struct {
		name   string
		cb     vm.Value
		want   string
		closed int
	}{
		{"some", gt(2), "true", 1},
		{"some", gt(9), "false", 0},
		{"every", gt(0), "true", 0},
		{"every", gt(1), "false", 1},
		{"find", gt(1), "2", 1},
		{"find", gt(9), "undefined", 0},
	}
	for _, c := range cases {
		m := newMock(v, nums(1, 2, 3)...)
		r := mustCall(t, v, m.obj, c.name, c.cb)
		s, _ := v.ToString(r)
		if s != c.want || m.closed != c.closed {
			t.Fatalf("%s = %q closed=%d, want %q closed=%d", c.name, s, m.closed, c.want, c.closed)
		}
	}
	for _, name := range []string{"some", "every", "find"} {
		m := newMock(v, nums(5)...)
		m.retMode = "throw"
		cb := gt(0)
		if name == "every" {
			cb = gt(9)
		}
		_, err := v.CallMethod(m.obj, name, cb)
		expectErr(t, err, "return boom")
	}

	// forEach visits every element with a counter.
	var seen []float64
	m := newMock(v, nums(7, 8)...)
	r := mustCall(t, v, m.obj, "forEach", native(v, func(args []vm.Value) (vm.Value, error) {
		seen = append(seen, args[0].Num, args[1].Num)
		return vm.UndefVal(), nil
	}))
	if !r.IsUndef() || len(seen) != 4 || seen[3] != 1 {
		t.Fatalf("forEach seen=%v", seen)
	}

	// reduce with and without an initial value.
	sum := native(v, func(args []vm.Value) (vm.Value, error) {
		return vm.NumVal(args[0].Num + args[1].Num + args[2].Num*100), nil
	})
	m = newMock(v, nums(1, 2, 3)...)
	if r := mustCall(t, v, m.obj, "reduce", sum); r.Num != 1+2+3+100+200 {
		t.Fatalf("reduce = %v", r.Num)
	}
	m = newMock(v, nums(1, 2)...)
	if r := mustCall(t, v, m.obj, "reduce", sum, vm.NumVal(10)); r.Num != 10+1+2+100 {
		t.Fatalf("reduce(init) = %v", r.Num)
	}
	m = newMock(v)
	if r := mustCall(t, v, m.obj, "reduce", sum, vm.NumVal(10)); r.Num != 10 {
		t.Fatalf("empty reduce(init) = %v", r.Num)
	}
	_, err := v.CallMethod(newMock(v).obj, "reduce", sum)
	expectErr(t, err, "Iterator.prototype.reduce of an empty iterator with no initial value.")

	// Callback errors close the source; next errors propagate without closing.
	for _, name := range []string{"forEach", "some", "every", "find", "reduce"} {
		m := newMock(v, nums(1, 2)...)
		_, err := v.CallMethod(m.obj, name, boom, vm.NumVal(0))
		expectErr(t, err, "cb boom")
		if m.closed != 1 {
			t.Fatalf("%s: callback error should close", name)
		}
		m = newMock(v, nums(1)...)
		m.nextErr = true
		_, err = v.CallMethod(m.obj, name, boom)
		expectErr(t, err, "next boom")
		if m.closed != 0 {
			t.Fatalf("%s: next error should not close", name)
		}
	}
	m = newMock(v, nums(1)...)
	m.nextErr = true
	_, err = v.CallMethod(m.obj, "toArray")
	expectErr(t, err, "next boom")
	m = newMock(v, nums(1)...)
	m.nextErr = true
	_, err = v.CallMethod(m.obj, "reduce", sum, vm.NumVal(0))
	expectErr(t, err, "next boom")
}

// symMethod defines fn as target's [Symbol.iterator] method.
func symMethod(v *vm.VM, target vm.Id, fn vm.HostFn) {
	v.DefineHidden(target, vm.SymIterator, v.NativeFunction("[Symbol.iterator]", 0, fn, vm.UndefValue()))
}

// TestHelperNextNonObjectThrowsTypeError checks that overwriting helper.next
// with a non-object value whose raw ref matches Realm.IterHelperNext does not
// bypass type checks in isHelperNext and throws TypeError on consumption.
func TestHelperNextNonObjectThrowsTypeError(t *testing.T) {
	// Build an iterator helper and craft a non-object value colliding with IterHelperNext.
	v := setupVM()
	if v.Realm.IterHelperNext == vm.NoID {
		t.Fatal("Realm.IterHelperNext was not initialized")
	}
	double := v.NativeFunction("double", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.NumVal(vm.Arg(args, 0).Num * 2), nil
	}, vm.UndefValue())
	helper, err := v.CallMethod(newMock(v, nums(1, 2)...).obj, "map", double)
	if err != nil {
		t.Fatalf("map failed: %v", err)
	}

	// Overwrite helper.next with a symbol whose ref matches IterHelperNext and
	// confirm consumption throws TypeError instead of calling helper.advance.
	fakeNext := vm.SymValue(uint32(v.Realm.IterHelperNext))
	v.Define(helper.Obj(), v.Names.Next, fakeNext)
	_, err = v.CallMethod(helper, "toArray")
	expectErr(t, err, "TypeError")
}
