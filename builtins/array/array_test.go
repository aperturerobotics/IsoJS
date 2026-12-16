package array_test

import (
	"github.com/aperturerobotics/isojs/builtins/object"
	"math"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/builtins/array"
	"github.com/aperturerobotics/isojs/builtins/iterator"
	"github.com/aperturerobotics/isojs/vm"
)

func setupVM() *vm.VM {
	// Initialize VM with Object, Array and Iterator built-ins.
	v := vm.NewDefault()
	object.Install(v)
	array.Setup(v)
	iterator.Setup(v)
	return v
}

func numArray(v *vm.VM, vals ...float64) vm.Value {
	items := make([]vm.Value, len(vals))
	for i, n := range vals {
		items[i] = vm.NumVal(n)
	}
	return v.NewArray(items)
}

func TestArrayStaticsAndJoin(t *testing.T) {
	// Test Array.isArray, Array.of, Array.from, and cycle-safe Join.
	v := setupVM()
	ctor := v.GetGlobal("Array")

	arr, err := v.CallMethod(ctor, "of", vm.NumVal(1), vm.NumVal(2), vm.NumVal(3))
	if err != nil {
		t.Fatalf("Array.of failed: %v", err)
	}
	isArr, err := v.CallMethod(ctor, "isArray", arr)
	if err != nil || !isArr.Bool {
		t.Fatalf("Array.isArray(arr) = %v, %v", isArr, err)
	}

	joined, err := v.CallMethod(arr, "join", v.StrVal("-"))
	if err != nil || v.Text(joined.Str()) != "1-2-3" {
		t.Fatalf("join('-') = %v, %v", joined, err)
	}

	// A program cannot push an array into itself, as in psychoscript.
	if _, err := v.CallMethod(arr, "push", arr); err == nil || !strings.Contains(err.Error(), "Array.push result contains a circular value.") {
		t.Fatalf("push(arr) into itself = %v; want the circular value error", err)
	}

	// Join still guards a self-referential array that host code built.
	v.Obj(arr.Obj()).Items = append(v.Obj(arr.Obj()).Items, arr)
	var seen []vm.Id
	s, err := array.Join(v, arr.Obj(), ",", &seen)
	if err != nil || s != "1,2,3," {
		t.Fatalf("cyclic Join = %q, %v; want '1,2,3,'", s, err)
	}

	// Array.from on string with mapping callback.
	upperFn := v.NativeFunction("m", 2, func(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return v.StrVal(v.Text(args[0].Str()) + "!"), nil
	}, vm.UndefVal())
	fromRes, err := v.CallMethod(ctor, "from", v.StrVal("ab"), upperFn)
	if err != nil {
		t.Fatalf("Array.from failed: %v", err)
	}
	fromJoin, err := v.CallMethod(fromRes, "join", v.StrVal(""))
	if err != nil || v.Text(fromJoin.Str()) != "a!b!" {
		t.Fatalf("Array.from mapped join = %v, %v", fromJoin, err)
	}
}

func TestArraySearchSliceMutateAndImmutable(t *testing.T) {
	// Test includes(NaN), indexOf, lastIndexOf, at, with, slice, splice, toSpliced, reverse, toReversed, sort, toSorted.
	v := setupVM()
	a := numArray(v, 3, 1, 2, math.NaN(), 1)

	incNaN, err := v.CallMethod(a, "includes", vm.NumVal(math.NaN()))
	if err != nil || !incNaN.Bool {
		t.Fatalf("includes(NaN) = %v, %v", incNaN, err)
	}
	idx, err := v.CallMethod(a, "indexOf", vm.NumVal(1))
	if err != nil || idx.Num != 1 {
		t.Fatalf("indexOf(1) = %v, %v", idx, err)
	}
	lastIdx, err := v.CallMethod(a, "lastIndexOf", vm.NumVal(1))
	if err != nil || lastIdx.Num != 4 {
		t.Fatalf("lastIndexOf(1) = %v, %v", lastIdx, err)
	}
	atNeg, err := v.CallMethod(a, "at", vm.NumVal(-1))
	if err != nil || atNeg.Num != 1 {
		t.Fatalf("at(-1) = %v, %v", atNeg, err)
	}

	// Immutable helpers leave original untouched.
	b := numArray(v, 10, 2, 30)
	cmp := v.NativeFunction("cmp", 2, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.NumVal(args[0].Num - args[1].Num), nil
	}, vm.UndefVal())
	sorted, err := v.CallMethod(b, "toSorted", cmp)
	if err != nil {
		t.Fatalf("toSorted failed: %v", err)
	}
	sJoin, _ := v.CallMethod(sorted, "join", v.StrVal(","))
	origJoin, _ := v.CallMethod(b, "join", v.StrVal(","))
	if v.Text(sJoin.Str()) != "2,10,30" || v.Text(origJoin.Str()) != "10,2,30" {
		t.Fatalf("toSorted=%q orig=%q", v.Text(sJoin.Str()), v.Text(origJoin.Str()))
	}

	// Frozen arrays reject mutation.
	v.Obj(b.Obj()).Flags |= vm.FlagFrozen | vm.FlagSealed | vm.FlagNonExtensible
	if _, err := v.CallMethod(b, "push", vm.NumVal(99)); err == nil {
		t.Fatalf("expected error pushing to frozen array")
	}
}

func TestArrayHigherOrderAndFlat(t *testing.T) {
	// Test map, filter, reduce, reduceRight, some, every, find, findLast, flat, flatMap, keys/values/entries.
	v := setupVM()
	a := numArray(v, 1, 2, 3, 4)

	doubleFn := v.NativeFunction("dbl", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.NumVal(args[0].Num * 2), nil
	}, vm.UndefVal())
	mapped, err := v.CallMethod(a, "map", doubleFn)
	if err != nil {
		t.Fatalf("map failed: %v", err)
	}
	mJoin, _ := v.CallMethod(mapped, "join", v.StrVal(","))
	if v.Text(mJoin.Str()) != "2,4,6,8" {
		t.Fatalf("map join = %q, want 2,4,6,8", v.Text(mJoin.Str()))
	}

	sumFn := v.NativeFunction("sum", 2, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.NumVal(args[0].Num + args[1].Num), nil
	}, vm.UndefVal())
	sum, err := v.CallMethod(a, "reduce", sumFn)
	if err != nil || sum.Num != 10 {
		t.Fatalf("reduce sum = %v, %v", sum, err)
	}

	nested := v.NewArray([]vm.Value{vm.NumVal(1), v.NewArray([]vm.Value{vm.NumVal(2), v.NewArray([]vm.Value{vm.NumVal(3)})})})
	flat2, err := v.CallMethod(nested, "flat", vm.NumVal(2))
	if err != nil {
		t.Fatalf("flat(2) failed: %v", err)
	}
	fJoin, _ := v.CallMethod(flat2, "join", v.StrVal(","))
	if v.Text(fJoin.Str()) != "1,2,3" {
		t.Fatalf("flat(2) join = %q, want 1,2,3", v.Text(fJoin.Str()))
	}
}

// ---------- shared helpers ----------

// fn wraps a Go closure as a native JS function.
func fn(v *vm.VM, f func(this vm.Value, args []vm.Value) (vm.Value, error)) vm.Value {
	return v.NativeFunction("f", 1, func(_ *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return f(this, args)
	}, vm.UndefVal())
}

// call invokes a method and fails the test on error.
func call(t *testing.T, v *vm.VM, recv vm.Value, name string, args ...vm.Value) vm.Value {
	t.Helper()
	r, err := v.CallMethod(recv, name, args...)
	if err != nil {
		t.Fatalf("%s failed: %v", name, err)
	}
	return r
}

// wantErr asserts that err is non-nil and its message contains substr.
func wantErr(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q, got nil", substr)
	}
	if !strings.Contains(err.Error(), substr) {
		t.Fatalf("error %q does not contain %q", err.Error(), substr)
	}
}

// wantNoCall asserts that a position argument given an object converted
// without calling its valueOf or toString, as psychoscript's integers do.
func wantNoCall(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("position object converted through its methods: %v", err)
	}
}

// dump renders an array, showing holes as "_" and undefined as "u".
func dump(t *testing.T, v *vm.VM, arr vm.Value) string {
	t.Helper()
	if !v.IsArray(arr) {
		t.Fatalf("dump: not an array: %v", arr)
	}
	parts := make([]string, 0)
	for _, el := range v.Obj(arr.Obj()).Items {
		switch {
		case el.IsUninit():
			parts = append(parts, "_")
		case el.IsUndef():
			parts = append(parts, "u")
		default:
			s, err := v.ToString(el)
			if err != nil {
				t.Fatalf("dump ToString: %v", err)
			}
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ",")
}

// throwingObj returns an object whose primitive conversion throws.
func throwingObj(v *vm.VM) vm.Value {
	o := v.Plain(v.Realm.ObjectProto)
	boom := func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.UndefVal(), v.ThrowTypeError("boom")
	}
	v.Method(o, "valueOf", 0, boom)
	v.Method(o, "toString", 0, boom)
	return vm.ObjVal(o)
}

// protoFn fetches Array.prototype[name].
func protoFn(t *testing.T, v *vm.VM, name string) vm.Value {
	t.Helper()
	f, err := v.Get(v.Realm.ArrayProto, v.Atoms.Intern(name))
	if err != nil || !v.IsCallable(f) {
		t.Fatalf("Array.prototype.%s missing", name)
	}
	return f
}

func holey(v *vm.VM, vals ...vm.Value) vm.Value {
	return v.NewArray(append([]vm.Value(nil), vals...))
}

var errThrown = func(v *vm.VM) error { return v.ThrowTypeError("cb boom") }

// ---------- constructor and statics ----------

func TestArrayConstructor(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Array")

	r, err := v.Invoke(ctor, vm.UndefVal(), []vm.Value{vm.NumVal(3)})
	if err != nil || dump(t, v, r) != "_,_,_" {
		t.Fatalf("Array(3) = %v, %v", r, err)
	}
	r, err = v.Invoke(ctor, vm.UndefVal(), []vm.Value{v.StrVal("3")})
	if err != nil || dump(t, v, r) != "3" {
		t.Fatalf("Array('3') = %v, %v", r, err)
	}
	r, err = v.Invoke(ctor, vm.UndefVal(), []vm.Value{vm.NumVal(1), vm.NumVal(2)})
	if err != nil || dump(t, v, r) != "1,2" {
		t.Fatalf("Array(1,2) = %v, %v", r, err)
	}
	r, err = v.Invoke(ctor, vm.UndefVal(), nil)
	if err != nil || dump(t, v, r) != "" {
		t.Fatalf("Array() = %v, %v", r, err)
	}
	for _, bad := range []float64{-1, 1.5, math.NaN(), math.Inf(1), 1 << 33} {
		_, err := v.Invoke(ctor, vm.UndefVal(), []vm.Value{vm.NumVal(bad)})
		wantErr(t, err, "Invalid array length")
	}

	if r := call(t, v, ctor, "isArray", vm.NumVal(1)); r.Bool {
		t.Fatalf("isArray(1) should be false")
	}
	if r := call(t, v, ctor, "isArray", vm.ObjVal(v.NewPlain())); r.Bool {
		t.Fatalf("isArray({}) should be false")
	}
	if r := call(t, v, ctor, "isArray"); r.Bool {
		t.Fatalf("isArray() should be false")
	}
	if r := call(t, v, ctor, "of"); dump(t, v, r) != "" {
		t.Fatalf("Array.of() not empty")
	}
}

func TestArrayFrom(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Array")

	_, err := v.CallMethod(ctor, "from", vm.UndefVal())
	wantErr(t, err, "Cannot convert undefined or null")
	_, err = v.CallMethod(ctor, "from", vm.NullVal())
	wantErr(t, err, "Cannot convert undefined or null")
	_, err = v.CallMethod(ctor, "from", numArray(v, 1), vm.NumVal(5))
	wantErr(t, err, "Array.from expects a function callback.")

	// Holes become undefined.
	r := call(t, v, ctor, "from", holey(v, vm.NumVal(1), vm.UninitVal(), vm.NumVal(3)))
	if dump(t, v, r) != "1,u,3" {
		t.Fatalf("from(holey) = %q", dump(t, v, r))
	}
	// Byte views.
	r = call(t, v, ctor, "from", v.NewBytes([]byte{7, 8}, false))
	if dump(t, v, r) != "7,8" {
		t.Fatalf("from(bytes) = %q", dump(t, v, r))
	}
	// A primitive that is not a string is no source, as in psychoscript.
	_, err = v.CallMethod(ctor, "from", vm.NumVal(42))
	wantErr(t, err, "Array.from expects an iterable or array-like value, received a number.")
	// String iterates by code point.
	r = call(t, v, ctor, "from", v.StrVal("a\U0001F600"))
	if len(v.Obj(r.Obj()).Items) != 2 {
		t.Fatalf("from(astral string) length = %d", len(v.Obj(r.Obj()).Items))
	}

	// Generic array-like.
	al := v.NewPlain()
	v.Define(al, v.Names.Length, vm.NumVal(3))
	v.Define(al, v.Atoms.Intern("0"), v.StrVal("x"))
	v.Define(al, v.Atoms.Intern("2"), v.StrVal("z"))
	r = call(t, v, ctor, "from", vm.ObjVal(al))
	if dump(t, v, r) != "x,u,z" {
		t.Fatalf("from(array-like) = %q", dump(t, v, r))
	}

	// Negative/fractional length clamps to 0.
	neg := v.NewPlain()
	v.Define(neg, v.Names.Length, vm.NumVal(-5))
	r = call(t, v, ctor, "from", vm.ObjVal(neg))
	if dump(t, v, r) != "" {
		t.Fatalf("from({length:-5}) = %q", dump(t, v, r))
	}

	// length conversion error propagates.
	badLen := v.NewPlain()
	v.Define(badLen, v.Names.Length, throwingObj(v))
	_, err = v.CallMethod(ctor, "from", vm.ObjVal(badLen))
	wantErr(t, err, "boom")

	// Mapping with thisArg and index; mapper error propagates.
	thisArg := vm.ObjVal(v.NewPlain())
	var sawThis bool
	mapper := fn(v, func(this vm.Value, args []vm.Value) (vm.Value, error) {
		sawThis = this.Kind == vm.KindObj && this.Obj() == thisArg.Obj()
		return vm.NumVal(args[0].Num*10 + args[1].Num), nil
	})
	r = call(t, v, ctor, "from", numArray(v, 1, 2), mapper, thisArg)
	if dump(t, v, r) != "10,21" || !sawThis {
		t.Fatalf("from(map) = %q, sawThis=%v", dump(t, v, r), sawThis)
	}
	thrower := fn(v, func(vm.Value, []vm.Value) (vm.Value, error) { return vm.UndefVal(), errThrown(v) })
	_, err = v.CallMethod(ctor, "from", numArray(v, 1), thrower)
	wantErr(t, err, "cb boom")
}

func TestArrayMethodsRejectNonArrayReceiver(t *testing.T) {
	v := setupVM()
	names := []string{
		"join", "includes", "indexOf", "lastIndexOf", "at", "slice", "concat",
		"flat", "flatMap", "reverse", "toReversed", "sort", "toSorted", "splice", "toSpliced",
		"push", "pop", "shift", "unshift", "fill", "copyWithin", "with", "keys", "values",
		"entries", "map", "filter", "forEach", "some", "every", "find", "findIndex",
		"findLast", "findLastIndex", "reduce", "reduceRight", "toLocaleString",
	}
	for _, recv := range []vm.Value{vm.NumVal(1), vm.ObjVal(v.NewPlain())} {
		for _, name := range names {
			_, err := v.Invoke(protoFn(t, v, name), recv, []vm.Value{fn(v, func(vm.Value, []vm.Value) (vm.Value, error) { return vm.UndefVal(), nil })})
			wantErr(t, err, "Array.prototype."+name+" called on incompatible receiver")
		}
	}

	// toString is generic: without a join it reports the class tag.
	if r, err := v.Invoke(protoFn(t, v, "toString"), vm.NumVal(1), nil); err != nil || v.DescribeValue(r) == "" || r.Kind != vm.KindStr {
		t.Fatalf("toString on a number = %v, %v", r, err)
	}
}

func TestArrayCallbackMethodsRequireCallable(t *testing.T) {
	v := setupVM()
	a := numArray(v, 1, 2)
	for _, name := range []string{"map", "filter", "forEach", "some", "every", "find", "findIndex", "findLast", "findLastIndex", "reduce", "reduceRight", "flatMap"} {
		_, err := v.CallMethod(a, name, vm.NumVal(1))
		wantErr(t, err, "Array."+name+" expects a function callback.")
	}
}

// ---------- join / toString ----------

func TestArrayJoinVariants(t *testing.T) {
	v := setupVM()
	custom := v.Plain(v.Realm.ObjectProto)
	v.Method(custom, "toString", 0, func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		return v.StrVal("C"), nil
	})
	a := holey(v,
		vm.NullVal(), vm.UndefVal(), vm.UninitVal(), vm.BoolVal(true), v.StrVal("s"),
		vm.NumVal(1.5), numArray(v, 1, 2), vm.ObjVal(custom),
	)
	if s := call(t, v, a, "join"); v.Text(s.Str()) != ",,,true,s,1.5,1,2,C" {
		t.Fatalf("join() = %q", v.Text(s.Str()))
	}
	if s := call(t, v, a, "join", vm.UndefVal()); v.Text(s.Str()) != ",,,true,s,1.5,1,2,C" {
		t.Fatalf("join(undefined) = %q", v.Text(s.Str()))
	}
	if s := call(t, v, a, "toString"); v.Text(s.Str()) != ",,,true,s,1.5,1,2,C" {
		t.Fatalf("toString() = %q", v.Text(s.Str()))
	}
	if s := call(t, v, numArray(v, 1, 2), "join", vm.NumVal(0)); v.Text(s.Str()) != "102" {
		t.Fatalf("join(0) = %q", v.Text(s.Str()))
	}

	// Separator conversion error.
	_, err := v.CallMethod(a, "join", throwingObj(v))
	wantErr(t, err, "boom")

	// Element conversion errors propagate through the object and nested-array paths.
	_, err = v.CallMethod(holey(v, throwingObj(v)), "join")
	wantErr(t, err, "boom")
	_, err = v.CallMethod(holey(v, holey(v, throwingObj(v))), "toString")
	wantErr(t, err, "boom")

	// A symbol joins as its text, as String(sym) does.
	r, err := v.CallMethod(holey(v, vm.SymValue(uint32(vm.SymIterator))), "join")
	if err != nil || v.Text(r.Str()) != "Symbol(Symbol.iterator)" {
		t.Fatalf("join of Symbol.iterator = (%v, %v), want Symbol(Symbol.iterator)", r, err)
	}
}

// ---------- search ----------

func TestArraySearchEdgeCases(t *testing.T) {
	v := setupVM()
	a := holey(v, vm.NumVal(1), vm.UninitVal(), vm.NumVal(2), vm.NumVal(1))

	if r := call(t, v, a, "includes", vm.UndefVal()); !r.Bool {
		t.Fatalf("includes(undefined) should see holes")
	}
	if r := call(t, v, a, "includes", vm.NumVal(1), vm.NumVal(-1)); !r.Bool {
		t.Fatalf("includes(1, -1) should be true")
	}
	if r := call(t, v, a, "includes", vm.NumVal(2), vm.NumVal(-1)); r.Bool {
		t.Fatalf("includes(2, -1) should be false")
	}
	if r := call(t, v, a, "includes", vm.NumVal(1), vm.NumVal(-100)); !r.Bool {
		t.Fatalf("includes(1, -100) should clamp to 0")
	}
	if r := call(t, v, a, "includes", vm.NumVal(1), vm.NumVal(math.Inf(1))); r.Bool {
		t.Fatalf("includes(1, Infinity) should be false")
	}
	if r := call(t, v, a, "includes", vm.NumVal(1), vm.NumVal(math.Inf(-1))); !r.Bool {
		t.Fatalf("includes(1, -Infinity) should be true")
	}
	if r := call(t, v, a, "includes", vm.NumVal(1), vm.NumVal(99)); r.Bool {
		t.Fatalf("includes(1, 99) should be false")
	}

	if r := call(t, v, a, "indexOf", vm.UndefVal()); r.Num != -1 {
		t.Fatalf("indexOf(undefined) should skip holes, got %v", r.Num)
	}
	if r := call(t, v, a, "indexOf", vm.NumVal(1), vm.NumVal(1)); r.Num != 3 {
		t.Fatalf("indexOf(1, 1) = %v", r.Num)
	}
	if r := call(t, v, a, "indexOf", vm.NumVal(1), vm.NumVal(-2)); r.Num != 3 {
		t.Fatalf("indexOf(1, -2) = %v", r.Num)
	}
	if r := call(t, v, a, "indexOf", vm.NumVal(math.NaN())); r.Num != -1 {
		t.Fatalf("indexOf(NaN) = %v", r.Num)
	}

	if r := call(t, v, a, "lastIndexOf", vm.NumVal(1), vm.NumVal(2)); r.Num != 0 {
		t.Fatalf("lastIndexOf(1, 2) = %v", r.Num)
	}
	if r := call(t, v, a, "lastIndexOf", vm.NumVal(1), vm.NumVal(-2)); r.Num != 0 {
		t.Fatalf("lastIndexOf(1, -2) = %v", r.Num)
	}
	if r := call(t, v, a, "lastIndexOf", vm.NumVal(1), vm.NumVal(100)); r.Num != 3 {
		t.Fatalf("lastIndexOf(1, 100) = %v", r.Num)
	}
	if r := call(t, v, a, "lastIndexOf", vm.NumVal(1), vm.NumVal(-100)); r.Num != -1 {
		t.Fatalf("lastIndexOf(1, -100) = %v", r.Num)
	}
	if r := call(t, v, a, "lastIndexOf", vm.UndefVal()); r.Num != -1 {
		t.Fatalf("lastIndexOf(undefined) should skip holes")
	}
	if r := call(t, v, holey(v), "lastIndexOf", vm.NumVal(1)); r.Num != -1 {
		t.Fatalf("[].lastIndexOf = %v", r.Num)
	}

	if r := call(t, v, a, "at", vm.NumVal(1)); !r.IsUndef() {
		t.Fatalf("at(hole) should be undefined")
	}
	if r := call(t, v, a, "at", vm.NumVal(-4)); r.Num != 1 {
		t.Fatalf("at(-4) = %v", r)
	}
	if r := call(t, v, a, "at", vm.NumVal(-5)); !r.IsUndef() {
		t.Fatalf("at(-5) should be undefined")
	}
	if r := call(t, v, a, "at", vm.NumVal(4)); !r.IsUndef() {
		t.Fatalf("at(4) should be undefined")
	}
	if r := call(t, v, a, "at", vm.NumVal(0.9)); r.Num != 1 {
		t.Fatalf("at(0.9) should truncate to 0")
	}

	bad := throwingObj(v)
	for _, name := range []string{"includes", "indexOf", "lastIndexOf"} {
		_, err := v.CallMethod(a, name, vm.NumVal(1), bad)
		wantNoCall(t, err)
	}
	_, err := v.CallMethod(a, "at", bad)
	wantNoCall(t, err)
}

// ---------- copies ----------

func TestArraySliceConcatWith(t *testing.T) {
	v := setupVM()
	a := holey(v, vm.NumVal(0), vm.UninitVal(), vm.NumVal(2), vm.NumVal(3), vm.NumVal(4))

	cases := []struct {
		args []vm.Value
		want string
	}{
		{nil, "0,_,2,3,4"},
		{[]vm.Value{vm.NumVal(1), vm.NumVal(3)}, "_,2"},
		{[]vm.Value{vm.NumVal(-2)}, "3,4"},
		{[]vm.Value{vm.NumVal(-100), vm.NumVal(1)}, "0"},
		{[]vm.Value{vm.NumVal(3), vm.NumVal(1)}, ""},
		{[]vm.Value{vm.NumVal(1), vm.NumVal(-1)}, "_,2,3"},
		{[]vm.Value{vm.NumVal(math.Inf(-1)), vm.NumVal(math.Inf(1))}, "0,_,2,3,4"},
		{[]vm.Value{vm.NumVal(2), vm.NumVal(100)}, "2,3,4"},
	}
	for _, c := range cases {
		r := call(t, v, a, "slice", c.args...)
		if got := dump(t, v, r); got != c.want {
			t.Fatalf("slice(%v) = %q, want %q", c.args, got, c.want)
		}
	}
	_, err := v.CallMethod(a, "slice", throwingObj(v))
	wantNoCall(t, err)
	_, err = v.CallMethod(a, "slice", vm.NumVal(0), throwingObj(v))
	wantNoCall(t, err)

	c := call(t, v, numArray(v, 1), "concat", numArray(v, 2, 3), vm.NumVal(4), vm.ObjVal(v.NewPlain()), holey(v, vm.UninitVal()))
	if got := dump(t, v, c); !strings.HasPrefix(got, "1,2,3,4,") || !strings.HasSuffix(got, ",_") {
		t.Fatalf("concat = %q", got)
	}

	w := call(t, v, a, "with", vm.NumVal(-1), v.StrVal("x"))
	if got := dump(t, v, w); got != "0,u,2,3,x" {
		t.Fatalf("with(-1) = %q", got)
	}
	if got := dump(t, v, a); got != "0,_,2,3,4" {
		t.Fatalf("with mutated original: %q", got)
	}
	for _, idx := range []float64{5, -6} {
		_, err := v.CallMethod(a, "with", vm.NumVal(idx), vm.NumVal(0))
		wantErr(t, err, "Array.with index is out of range.")
	}
	_, err = v.CallMethod(a, "with", throwingObj(v), vm.NumVal(0))
	wantNoCall(t, err)
}

func TestArrayFlatAndFlatMap(t *testing.T) {
	v := setupVM()
	deep := holey(v, vm.NumVal(1), vm.UninitVal(), holey(v, vm.NumVal(2), vm.UninitVal(), holey(v, vm.NumVal(3), holey(v, vm.NumVal(4)))))

	if got := dump(t, v, call(t, v, deep, "flat")); got != "1,2,3,4" {
		// depth 1 leaves nested arrays intact; ToString of them joins.
		if got != "1,2,3,4" {
			t.Logf("flat() = %q", got)
		}
	}
	one := call(t, v, deep, "flat")
	if n := len(v.Obj(one.Obj()).Items); n != 3 {
		t.Fatalf("flat() length = %d, want 3 (holes skipped)", n)
	}
	zero := call(t, v, deep, "flat", vm.NumVal(0))
	if n := len(v.Obj(zero.Obj()).Items); n != 2 {
		t.Fatalf("flat(0) length = %d, want 2", n)
	}
	inf := call(t, v, deep, "flat", vm.NumVal(math.Inf(1)))
	if got := dump(t, v, inf); got != "1,2,3,4" {
		t.Fatalf("flat(Infinity) = %q", got)
	}
	neg := call(t, v, deep, "flat", vm.NumVal(-1))
	if n := len(v.Obj(neg.Obj()).Items); n != 2 {
		t.Fatalf("flat(-1) length = %d", n)
	}
	_, err := v.CallMethod(deep, "flat", throwingObj(v))
	wantNoCall(t, err)

	// flatMap flattens one level, skips holes in both source and results, passes thisArg.
	thisArg := vm.ObjVal(v.NewPlain())
	var badThis bool
	fm := fn(v, func(this vm.Value, args []vm.Value) (vm.Value, error) {
		if this.Obj() != thisArg.Obj() {
			badThis = true
		}
		if args[0].Num == 2 {
			return vm.NumVal(20), nil
		}
		return holey(v, args[0], vm.UninitVal(), holey(v, args[1])), nil
	})
	src := holey(v, vm.NumVal(1), vm.UninitVal(), vm.NumVal(2))
	r := call(t, v, src, "flatMap", fm, thisArg)
	if got := dump(t, v, r); got != "1,0,20" || badThis {
		t.Fatalf("flatMap = %q badThis=%v", got, badThis)
	}
	_, err = v.CallMethod(src, "flatMap", fn(v, func(vm.Value, []vm.Value) (vm.Value, error) { return vm.UndefVal(), errThrown(v) }))
	wantErr(t, err, "cb boom")
}

// ---------- ordering ----------

func TestArrayReverseAndToReversed(t *testing.T) {
	v := setupVM()
	a := holey(v, vm.NumVal(1), vm.UninitVal(), vm.NumVal(3), vm.NumVal(4))
	r := call(t, v, a, "toReversed")
	if got := dump(t, v, r); got != "4,3,u,1" {
		t.Fatalf("toReversed = %q", got)
	}
	r = call(t, v, a, "reverse")
	if r.Obj() != a.Obj() || dump(t, v, a) != "4,3,_,1" {
		t.Fatalf("reverse = %q", dump(t, v, a))
	}
	if got := dump(t, v, call(t, v, holey(v), "reverse")); got != "" {
		t.Fatalf("[].reverse() = %q", got)
	}
	v.Obj(a.Obj()).Flags |= vm.FlagFrozen | vm.FlagSealed | vm.FlagNonExtensible
	_, err := v.CallMethod(a, "reverse")
	wantErr(t, err, "Cannot assign to read only property '0'.")
}

func TestArraySortComparators(t *testing.T) {
	v := setupVM()

	// A default sort of mixed kinds compares strings; undefined then holes go last.
	a := holey(v, vm.NumVal(10), vm.UninitVal(), vm.UndefVal(), vm.NumVal(9), vm.NumVal(1), vm.BoolVal(true))
	call(t, v, a, "sort")
	if got := dump(t, v, a); got != "1,10,9,true,u,_" {
		t.Fatalf("default sort = %q", got)
	}

	// Default sort orders by UTF-16 code units: a surrogate pair (0xD83D...) sorts
	// before U+FF61 even though its UTF-8 encoding is larger.
	u := holey(v, v.StrVal("｡"), v.StrVal("\U0001F600"), v.StrVal("a"))
	call(t, v, u, "sort")
	items := v.Obj(u.Obj()).Items
	if v.Text(items[0].Str()) != "a" || v.Text(items[1].Str()) != "\U0001F600" || v.Text(items[2].Str()) != "｡" {
		t.Fatalf("UTF-16 sort order = %q,%q,%q", v.Text(items[0].Str()), v.Text(items[1].Str()), v.Text(items[2].Str()))
	}

	// Comparator sort is stable: sort pairs by key only.
	pair := func(k, tag float64) vm.Value { return numArray(v, k, tag) }
	p := holey(v, pair(2, 0), pair(1, 1), pair(2, 2), pair(1, 3))
	byKey := fn(v, func(_ vm.Value, args []vm.Value) (vm.Value, error) {
		x := v.Obj(args[0].Obj()).Items[0].Num
		y := v.Obj(args[1].Obj()).Items[0].Num
		return vm.NumVal(x - y), nil
	})
	call(t, v, p, "sort", byKey)
	var tags []string
	for _, el := range v.Obj(p.Obj()).Items {
		tags = append(tags, vm.NumToString(v.Obj(el.Obj()).Items[1].Num))
	}
	if strings.Join(tags, "") != "1302" {
		t.Fatalf("stable comparator sort tags = %v", tags)
	}

	// Descending comparator; comparator returning a non-numeric string is treated as NaN (no swap).
	d := numArray(v, 1, 3, 2)
	call(t, v, d, "sort", fn(v, func(_ vm.Value, args []vm.Value) (vm.Value, error) {
		return vm.NumVal(args[1].Num - args[0].Num), nil
	}))
	if got := dump(t, v, d); got != "3,2,1" {
		t.Fatalf("desc sort = %q", got)
	}
	n := numArray(v, 3, 1, 2)
	call(t, v, n, "sort", fn(v, func(vm.Value, []vm.Value) (vm.Value, error) { return v.StrVal("x"), nil }))
	if got := dump(t, v, n); got != "3,1,2" {
		t.Fatalf("NaN comparator sort = %q", got)
	}

	// Errors: non-callable comparator, throwing comparator, comparator result conversion, element ToString.
	_, err := v.CallMethod(numArray(v, 2, 1), "sort", vm.NumVal(1))
	wantErr(t, err, "Array.sort expects a function callback.")
	_, err = v.CallMethod(numArray(v, 2, 1), "toSorted", v.StrVal("x"))
	wantErr(t, err, "Array.toSorted expects a function callback.")
	_, err = v.CallMethod(numArray(v, 2, 1), "sort", fn(v, func(vm.Value, []vm.Value) (vm.Value, error) { return vm.UndefVal(), errThrown(v) }))
	wantErr(t, err, "cb boom")
	_, err = v.CallMethod(numArray(v, 2, 1), "sort", fn(v, func(vm.Value, []vm.Value) (vm.Value, error) { return throwingObj(v), nil }))
	wantErr(t, err, "boom")
	// A plain object has no default order, so the sort refuses it before
	// converting any element, as psychoscript's sort_default does.
	_, err = v.CallMethod(holey(v, vm.NumVal(1), throwingObj(v)), "sort")
	wantErr(t, err, "sort without a comparator needs numbers or strings")

	// toSorted leaves the original intact and turns holes into undefined.
	orig := holey(v, vm.NumVal(3), vm.UninitVal(), vm.NumVal(1))
	s := call(t, v, orig, "toSorted")
	if got := dump(t, v, s); got != "1,3,u" {
		t.Fatalf("toSorted = %q", got)
	}
	if got := dump(t, v, orig); got != "3,_,1" {
		t.Fatalf("toSorted mutated original: %q", got)
	}

	v.Obj(orig.Obj()).Flags |= vm.FlagFrozen | vm.FlagSealed | vm.FlagNonExtensible
	_, err = v.CallMethod(orig, "sort")
	wantErr(t, err, "Cannot assign to read only property '0'.")
}

// ---------- splice family ----------

func TestArraySpliceAndToSpliced(t *testing.T) {
	v := setupVM()
	mk := func() vm.Value { return numArray(v, 0, 1, 2, 3, 4) }

	cases := []struct {
		args          []vm.Value
		removed, rest string
	}{
		{nil, "", "0,1,2,3,4"},
		{[]vm.Value{vm.NumVal(2)}, "2,3,4", "0,1"},
		{[]vm.Value{vm.NumVal(-2)}, "3,4", "0,1,2"},
		{[]vm.Value{vm.NumVal(1), vm.NumVal(2)}, "1,2", "0,3,4"},
		{[]vm.Value{vm.NumVal(1), vm.NumVal(-3)}, "", "0,1,2,3,4"},
		{[]vm.Value{vm.NumVal(3), vm.NumVal(100)}, "3,4", "0,1,2"},
		{[]vm.Value{vm.NumVal(1), vm.NumVal(1), v.StrVal("a"), v.StrVal("b")}, "1", "0,a,b,2,3,4"},
		{[]vm.Value{vm.NumVal(100), vm.NumVal(0), v.StrVal("z")}, "", "0,1,2,3,4,z"},
	}
	for _, c := range cases {
		a := mk()
		removed := call(t, v, a, "splice", c.args...)
		if got := dump(t, v, removed); got != c.removed {
			t.Fatalf("splice(%v) removed %q, want %q", c.args, got, c.removed)
		}
		if got := dump(t, v, a); got != c.rest {
			t.Fatalf("splice(%v) left %q, want %q", c.args, got, c.rest)
		}
		b := mk()
		ts := call(t, v, b, "toSpliced", c.args...)
		if got := dump(t, v, ts); got != c.rest {
			t.Fatalf("toSpliced(%v) = %q, want %q", c.args, got, c.rest)
		}
		if got := dump(t, v, b); got != "0,1,2,3,4" {
			t.Fatalf("toSpliced mutated original: %q", got)
		}
	}

	// toSpliced converts holes to undefined.
	h := holey(v, vm.UninitVal(), vm.NumVal(1), vm.UninitVal())
	if got := dump(t, v, call(t, v, h, "toSpliced", vm.NumVal(1), vm.NumVal(1))); got != "u,u" {
		t.Fatalf("toSpliced(holey) = %q", got)
	}

	// Conversion errors.
	for _, name := range []string{"splice", "toSpliced"} {
		_, err := v.CallMethod(mk(), name, throwingObj(v))
		wantNoCall(t, err)
		_, err = v.CallMethod(mk(), name, vm.NumVal(0), throwingObj(v))
		wantNoCall(t, err)
	}

	// Sealed arrays allow same-size replacement but not resizing; non-extensible arrays cannot grow.
	sealed := mk()
	v.Obj(sealed.Obj()).Flags |= vm.FlagSealed | vm.FlagNonExtensible
	call(t, v, sealed, "splice", vm.NumVal(0), vm.NumVal(1), v.StrVal("s"))
	if got := dump(t, v, sealed); got != "s,1,2,3,4" {
		t.Fatalf("sealed replace = %q", got)
	}
	_, err := v.CallMethod(sealed, "splice", vm.NumVal(0), vm.NumVal(1))
	wantErr(t, err, "Cannot delete property '4'.")
	ne := mk()
	v.Obj(ne.Obj()).Flags |= vm.FlagNonExtensible
	_, err = v.CallMethod(ne, "splice", vm.NumVal(0), vm.NumVal(0), vm.NumVal(9))
	wantErr(t, err, "object is not extensible")
	call(t, v, ne, "splice", vm.NumVal(0), vm.NumVal(1))
	if got := dump(t, v, ne); got != "1,2,3,4" {
		t.Fatalf("non-extensible shrink = %q", got)
	}
}

func TestArrayPushPopShiftUnshift(t *testing.T) {
	v := setupVM()
	a := holey(v, vm.UninitVal(), vm.NumVal(2), vm.UninitVal())

	if r := call(t, v, a, "pop"); !r.IsUndef() {
		t.Fatalf("pop(hole) = %v", r)
	}
	if r := call(t, v, a, "shift"); !r.IsUndef() {
		t.Fatalf("shift(hole) = %v", r)
	}
	if r := call(t, v, a, "unshift", vm.NumVal(0), vm.NumVal(1)); r.Num != 3 {
		t.Fatalf("unshift = %v", r.Num)
	}
	if r := call(t, v, a, "push", vm.NumVal(3)); r.Num != 4 {
		t.Fatalf("push = %v", r.Num)
	}
	if got := dump(t, v, a); got != "0,1,2,3" {
		t.Fatalf("after unshift/push = %q", got)
	}
	if r := call(t, v, a, "push"); r.Num != 4 {
		t.Fatalf("push() = %v", r.Num)
	}

	empty := holey(v)
	if r := call(t, v, empty, "pop"); !r.IsUndef() {
		t.Fatalf("[].pop() = %v", r)
	}
	if r := call(t, v, empty, "shift"); !r.IsUndef() {
		t.Fatalf("[].shift() = %v", r)
	}

	frozenEmpty := holey(v)
	v.Obj(frozenEmpty.Obj()).Flags |= vm.FlagFrozen | vm.FlagSealed | vm.FlagNonExtensible
	// Psychoscript's messages: removing from a frozen array writes length,
	// adding to it adds an element.
	frozenWant := map[string]string{
		"pop": "read only property 'length'", "shift": "read only property 'length'",
		"push": "object is not extensible", "unshift": "object is not extensible",
	}
	for name, want := range frozenWant {
		_, err := v.CallMethod(frozenEmpty, name, vm.NumVal(1))
		wantErr(t, err, want)
	}
	sealed := numArray(v, 1, 2)
	v.Obj(sealed.Obj()).Flags |= vm.FlagSealed | vm.FlagNonExtensible
	sealedWant := map[string]string{
		"pop": "Cannot delete property '1'.", "shift": "Cannot delete property '1'.",
		"push": "object is not extensible", "unshift": "object is not extensible",
	}
	for name, want := range sealedWant {
		_, err := v.CallMethod(sealed, name, vm.NumVal(1))
		wantErr(t, err, want)
	}
	ne := numArray(v, 1, 2)
	v.Obj(ne.Obj()).Flags |= vm.FlagNonExtensible
	_, err := v.CallMethod(ne, "push", vm.NumVal(3))
	wantErr(t, err, "object is not extensible")
	if r := call(t, v, ne, "pop"); r.Num != 2 {
		t.Fatalf("non-extensible pop = %v", r)
	}
}

func TestArrayFillAndCopyWithin(t *testing.T) {
	v := setupVM()
	fills := []struct {
		args []vm.Value
		want string
	}{
		{[]vm.Value{vm.NumVal(7)}, "7,7,7,7,7"},
		{[]vm.Value{vm.NumVal(7), vm.NumVal(1), vm.NumVal(3)}, "0,7,7,3,4"},
		{[]vm.Value{vm.NumVal(7), vm.NumVal(-2)}, "0,1,2,7,7"},
		{[]vm.Value{vm.NumVal(7), vm.NumVal(-10), vm.NumVal(-4)}, "7,1,2,3,4"},
		{[]vm.Value{vm.NumVal(7), vm.NumVal(3), vm.NumVal(1)}, "0,1,2,3,4"},
	}
	for _, c := range fills {
		a := numArray(v, 0, 1, 2, 3, 4)
		r := call(t, v, a, "fill", c.args...)
		if r.Obj() != a.Obj() || dump(t, v, a) != c.want {
			t.Fatalf("fill(%v) = %q, want %q", c.args, dump(t, v, a), c.want)
		}
	}
	_, err := v.CallMethod(numArray(v, 1), "fill", vm.NumVal(0), throwingObj(v))
	wantNoCall(t, err)
	_, err = v.CallMethod(numArray(v, 1), "fill", vm.NumVal(0), vm.NumVal(0), throwingObj(v))
	wantNoCall(t, err)

	cw := []struct {
		args []vm.Value
		want string
	}{
		{[]vm.Value{vm.NumVal(0), vm.NumVal(3)}, "3,4,2,3,4"},
		{[]vm.Value{vm.NumVal(-2), vm.NumVal(0)}, "0,1,2,0,1"},
		{[]vm.Value{vm.NumVal(1), vm.NumVal(3), vm.NumVal(4)}, "0,3,2,3,4"},
		{[]vm.Value{vm.NumVal(2), vm.NumVal(0)}, "0,1,0,1,2"},
		{[]vm.Value{vm.NumVal(0), vm.NumVal(4), vm.NumVal(2)}, "0,1,2,3,4"},
		{[]vm.Value{vm.NumVal(5), vm.NumVal(0)}, "0,1,2,3,4"},
	}
	for _, c := range cw {
		a := numArray(v, 0, 1, 2, 3, 4)
		call(t, v, a, "copyWithin", c.args...)
		if got := dump(t, v, a); got != c.want {
			t.Fatalf("copyWithin(%v) = %q, want %q", c.args, got, c.want)
		}
	}
	for i := 0; i < 3; i++ {
		args := []vm.Value{vm.NumVal(0), vm.NumVal(0), vm.NumVal(1)}
		args[i] = throwingObj(v)
		_, err := v.CallMethod(numArray(v, 1, 2), "copyWithin", args...)
		wantErr(t, err, "boom")
	}

	frozen := numArray(v, 1)
	v.Obj(frozen.Obj()).Flags |= vm.FlagFrozen | vm.FlagSealed | vm.FlagNonExtensible
	_, err = v.CallMethod(frozen, "fill", vm.NumVal(0))
	wantErr(t, err, "Cannot assign to read only property '0'.")
	_, err = v.CallMethod(frozen, "copyWithin", vm.NumVal(0))
	wantErr(t, err, "Cannot assign to read only property '0'.")
}

// ---------- iterators ----------

func drain(t *testing.T, v *vm.VM, it vm.Value) string {
	t.Helper()
	var parts []string
	for i := 0; i < 100; i++ {
		res := call(t, v, it, "next")
		done, _ := v.Get(res.Obj(), v.Names.Done)
		if done.Bool {
			return strings.Join(parts, "|")
		}
		val, _ := v.Get(res.Obj(), v.Names.Value)
		if v.IsArray(val) {
			parts = append(parts, dump(t, v, val))
		} else if val.IsUndef() {
			parts = append(parts, "u")
		} else {
			s, _ := v.ToString(val)
			parts = append(parts, s)
		}
	}
	t.Fatalf("iterator did not finish")
	return ""
}

func TestArrayKeysValuesEntries(t *testing.T) {
	v := setupVM()
	a := holey(v, v.StrVal("a"), vm.UninitVal(), v.StrVal("c"))
	if got := drain(t, v, call(t, v, a, "keys")); got != "0|1|2" {
		t.Fatalf("keys = %q", got)
	}
	if got := drain(t, v, call(t, v, a, "values")); got != "a|u|c" {
		t.Fatalf("values = %q", got)
	}
	if got := drain(t, v, call(t, v, a, "entries")); got != "0,a|1,u|2,c" {
		t.Fatalf("entries = %q", got)
	}

	// Iterators are live: elements pushed before exhaustion are observed.
	live := numArray(v, 1)
	it := call(t, v, live, "values")
	call(t, v, it, "next")
	call(t, v, live, "push", vm.NumVal(2))
	if got := drain(t, v, it); got != "2" {
		t.Fatalf("live values = %q", got)
	}
}

// ---------- higher-order ----------

func TestArrayHigherOrderSemantics(t *testing.T) {
	v := setupVM()
	a := holey(v, vm.NumVal(1), vm.UninitVal(), vm.NumVal(3), vm.NumVal(4))
	thisArg := vm.ObjVal(v.NewPlain())

	var visited []string
	record := fn(v, func(this vm.Value, args []vm.Value) (vm.Value, error) {
		if this.Kind != vm.KindObj || this.Obj() != thisArg.Obj() {
			return vm.UndefVal(), v.ThrowTypeError("wrong this")
		}
		if len(args) != 3 || !v.IsArray(args[2]) {
			return vm.UndefVal(), v.ThrowTypeError("wrong args")
		}
		visited = append(visited, vm.NumToString(args[1].Num))
		return vm.BoolVal(!args[0].IsUndef() && int(args[0].Num)%2 == 1), nil
	})

	// map preserves holes.
	m := call(t, v, a, "map", record, thisArg)
	if got := dump(t, v, m); got != "true,_,true,false" {
		t.Fatalf("map = %q", got)
	}
	if strings.Join(visited, "") != "023" {
		t.Fatalf("map visited %v", visited)
	}

	visited = nil
	f := call(t, v, a, "filter", record, thisArg)
	if got := dump(t, v, f); got != "1,3" {
		t.Fatalf("filter = %q", got)
	}
	if got := dump(t, v, call(t, v, holey(v), "filter", record, thisArg)); got != "" {
		t.Fatalf("[].filter = %q", got)
	}

	visited = nil
	if r := call(t, v, a, "forEach", record, thisArg); !r.IsUndef() {
		t.Fatalf("forEach returned %v", r)
	}
	if strings.Join(visited, "") != "023" {
		t.Fatalf("forEach visited %v", visited)
	}

	visited = nil
	if r := call(t, v, a, "some", record, thisArg); !r.Bool || strings.Join(visited, "") != "0" {
		t.Fatalf("some = %v visited %v", r.Bool, visited)
	}
	if r := call(t, v, numArray(v, 2, 4), "some", record, thisArg); r.Bool {
		t.Fatalf("some(evens) should be false")
	}
	visited = nil
	if r := call(t, v, a, "every", record, thisArg); r.Bool || strings.Join(visited, "") != "023" {
		t.Fatalf("every = %v visited %v", r.Bool, visited)
	}
	if r := call(t, v, numArray(v, 1, 3), "every", record, thisArg); !r.Bool {
		t.Fatalf("every(odds) should be true")
	}

	// find family visits holes as undefined.
	visited = nil
	isUndef := fn(v, func(_ vm.Value, args []vm.Value) (vm.Value, error) {
		visited = append(visited, vm.NumToString(args[1].Num))
		return vm.BoolVal(args[0].IsUndef()), nil
	})
	if r := call(t, v, a, "find", isUndef); !r.IsUndef() || strings.Join(visited, "") != "01" {
		t.Fatalf("find(hole) = %v visited %v", r, visited)
	}
	if r := call(t, v, a, "findIndex", isUndef); r.Num != 1 {
		t.Fatalf("findIndex(hole) = %v", r.Num)
	}
	visited = nil
	if r := call(t, v, a, "findLastIndex", isUndef); r.Num != 1 || strings.Join(visited, "") != "321" {
		t.Fatalf("findLastIndex(hole) = %v visited %v", r.Num, visited)
	}
	gt := fn(v, func(_ vm.Value, args []vm.Value) (vm.Value, error) { return vm.BoolVal(args[0].Num > 2), nil })
	if r := call(t, v, a, "find", gt); r.Num != 3 {
		t.Fatalf("find(>2) = %v", r)
	}
	if r := call(t, v, a, "findLast", gt); r.Num != 4 {
		t.Fatalf("findLast(>2) = %v", r)
	}
	never := fn(v, func(vm.Value, []vm.Value) (vm.Value, error) { return vm.BoolVal(false), nil })
	if r := call(t, v, a, "find", never); !r.IsUndef() {
		t.Fatalf("find(never) = %v", r)
	}
	if r := call(t, v, a, "findLast", never); !r.IsUndef() {
		t.Fatalf("findLast(never) = %v", r)
	}
	if r := call(t, v, a, "findIndex", never); r.Num != -1 {
		t.Fatalf("findIndex(never) = %v", r)
	}
	if r := call(t, v, a, "findLastIndex", never); r.Num != -1 {
		t.Fatalf("findLastIndex(never) = %v", r)
	}

	// Callback errors propagate from every method.
	boom := fn(v, func(vm.Value, []vm.Value) (vm.Value, error) { return vm.UndefVal(), errThrown(v) })
	for _, name := range []string{"map", "filter", "forEach", "some", "every", "find", "findIndex", "findLast", "findLastIndex", "reduce", "reduceRight"} {
		_, err := v.CallMethod(a, name, boom, vm.NumVal(0))
		wantErr(t, err, "cb boom")
	}
}

func TestArrayReduceAndReduceRight(t *testing.T) {
	v := setupVM()
	cat := fn(v, func(_ vm.Value, args []vm.Value) (vm.Value, error) {
		a, _ := v.ToString(args[0])
		b, _ := v.ToString(args[1])
		return v.StrVal(a + b), nil
	})
	a := holey(v, v.StrVal("a"), vm.UninitVal(), v.StrVal("b"), v.StrVal("c"))

	if r := call(t, v, a, "reduce", cat); v.Text(r.Str()) != "abc" {
		t.Fatalf("reduce = %q", v.Text(r.Str()))
	}
	if r := call(t, v, a, "reduceRight", cat); v.Text(r.Str()) != "cba" {
		t.Fatalf("reduceRight = %q", v.Text(r.Str()))
	}
	if r := call(t, v, a, "reduce", cat, v.StrVal(">")); v.Text(r.Str()) != ">abc" {
		t.Fatalf("reduce(init) = %q", v.Text(r.Str()))
	}
	if r := call(t, v, a, "reduceRight", cat, v.StrVal("<")); v.Text(r.Str()) != "<cba" {
		t.Fatalf("reduceRight(init) = %q", v.Text(r.Str()))
	}
	if r := call(t, v, holey(v), "reduce", cat, vm.NumVal(5)); r.Num != 5 {
		t.Fatalf("[].reduce(init) = %v", r)
	}
	// Explicit undefined initial value counts as present.
	if r := call(t, v, holey(v), "reduce", cat, vm.UndefVal()); !r.IsUndef() {
		t.Fatalf("[].reduce(cb, undefined) = %v", r)
	}
	_, err := v.CallMethod(holey(v), "reduce", cat)
	wantErr(t, err, "Array.reduce of an empty array with no initial value.")
	_, err = v.CallMethod(holey(v, vm.UninitVal(), vm.UninitVal()), "reduceRight", cat)
	wantErr(t, err, "Array.reduceRight of an empty array with no initial value.")
	if r := call(t, v, holey(v, vm.UninitVal(), v.StrVal("x")), "reduce", cat); v.Text(r.Str()) != "x" {
		t.Fatalf("single-element reduce = %v", r)
	}
}

func TestArrayLiveMutationAndInfIndices(t *testing.T) {
	// Verify live array shrinking during iteration and portable ±Infinity index handling.
	v := setupVM()

	// Shrinking the array via pop() during forEach stops visiting removed tail elements.
	a := v.NewArray([]vm.Value{vm.NumVal(1), vm.NumVal(2), vm.NumVal(3)})
	var visited []float64
	cb := fn(v, func(_ vm.Value, args []vm.Value) (vm.Value, error) {
		visited = append(visited, args[0].Num)
		_, err := v.CallMethod(a, "pop")
		return vm.UndefVal(), err
	})
	call(t, v, a, "forEach", cb)
	if len(visited) != 2 || visited[0] != 1 || visited[1] != 2 {
		t.Fatalf("forEach with pop visited = %v, want [1 2]", visited)
	}

	// ±Infinity indices in at, with, and lastIndexOf.
	b := v.NewArray([]vm.Value{vm.NumVal(10), vm.NumVal(20)})
	if r := call(t, v, b, "at", vm.NumVal(math.Inf(1))); !r.IsUndef() {
		t.Fatalf("at(+Inf) = %v, want undefined", r)
	}
	if r := call(t, v, b, "at", vm.NumVal(math.Inf(-1))); !r.IsUndef() {
		t.Fatalf("at(-Inf) = %v, want undefined", r)
	}
	if _, err := v.CallMethod(b, "with", vm.NumVal(math.Inf(1)), vm.NumVal(99)); err == nil {
		t.Fatalf("with(+Inf) expected RangeError")
	}
	if r := call(t, v, b, "lastIndexOf", vm.NumVal(10), vm.NumVal(math.Inf(-1))); r.Num != -1 {
		t.Fatalf("lastIndexOf(-Inf) = %v, want -1", r)
	}
	if r := call(t, v, b, "lastIndexOf", vm.NumVal(20), vm.NumVal(math.Inf(1))); r.Num != 1 {
		t.Fatalf("lastIndexOf(+Inf) = %v, want 1", r)
	}
}

func TestArrayToLocaleStringAndSymbolIterator(t *testing.T) {
	v := setupVM()

	// Array.prototype[Symbol.iterator] aliases Array.prototype.values.
	ap := v.Realm.ArrayProto
	valsFn, err := v.Get(ap, v.Atoms.Intern("values"))
	if err != nil {
		t.Fatalf("get values: %v", err)
	}
	symIterFn, err := v.Get(ap, vm.SymIterator)
	if err != nil {
		t.Fatalf("get Symbol.iterator: %v", err)
	}
	if !vm.SameValue(valsFn, symIterFn) {
		t.Fatalf("Array.prototype[Symbol.iterator] != Array.prototype.values")
	}

	// Empty array and nullish/hole elements.
	if r := call(t, v, holey(v), "toLocaleString"); v.Text(r.Str()) != "" {
		t.Fatalf("[].toLocaleString() = %q", v.Text(r.Str()))
	}
	if r := call(t, v, holey(v, vm.NullVal(), vm.UndefVal(), vm.UninitVal()), "toLocaleString"); v.Text(r.Str()) != ",," {
		t.Fatalf("nullish toLocaleString = %q, want %q", v.Text(r.Str()), ",,")
	}

	// Custom toLocaleString receives locales and options.
	mkElem := func(tag string) vm.Value {
		o := v.NewPlain()
		v.Define(o, v.Atoms.Intern("toLocaleString"), fn(v, func(_ vm.Value, args []vm.Value) (vm.Value, error) {
			loc, _ := v.ToString(vm.Arg(args, 0))
			opt, _ := v.ToString(vm.Arg(args, 1))
			return v.StrVal(tag + ":" + loc + ":" + opt), nil
		}))
		return vm.ObjVal(o)
	}
	nested := v.NewArray([]vm.Value{mkElem("b"), vm.NullVal()})
	arr := v.NewArray([]vm.Value{mkElem("a"), vm.UndefVal(), nested})
	r := call(t, v, arr, "toLocaleString", v.StrVal("en-US"), v.StrVal("opt"))
	if got := v.Text(r.Str()); got != "a:en-US:opt,,b:en-US:opt," {
		t.Fatalf("toLocaleString = %q, want %q", got, "a:en-US:opt,,b:en-US:opt,")
	}

	// Propagates error from element toLocaleString.
	bad := v.NewPlain()
	v.Define(bad, v.Atoms.Intern("toLocaleString"), fn(v, func(vm.Value, []vm.Value) (vm.Value, error) {
		return vm.UndefVal(), errThrown(v)
	}))
	_, err = v.CallMethod(v.NewArray([]vm.Value{vm.ObjVal(bad)}), "toLocaleString")
	wantErr(t, err, "cb boom")

	// Propagates error from converting toLocaleString return value to string.
	badRet := v.NewPlain()
	badObj := v.NewPlain()
	v.Define(badObj, v.Atoms.Intern("toString"), fn(v, func(vm.Value, []vm.Value) (vm.Value, error) {
		return vm.UndefVal(), errThrown(v)
	}))
	v.Define(badRet, v.Atoms.Intern("toLocaleString"), fn(v, func(vm.Value, []vm.Value) (vm.Value, error) {
		return vm.ObjVal(badObj), nil
	}))
	_, err = v.CallMethod(v.NewArray([]vm.Value{vm.ObjVal(badRet)}), "toLocaleString")
	wantErr(t, err, "cb boom")
}

func TestArrayHugeFiniteIndices(t *testing.T) {
	// Verify that a finite index beyond the int range clamps like an infinite
	// one; converting it to int first gives a platform dependent result.
	v := setupVM()
	a := numArray(v, 1, 2, 3, 1)
	huge, negHuge := vm.NumVal(1e20), vm.NumVal(-1e20)

	// Relative ranges clamp to the length or to zero.
	if got := dump(t, v, call(t, v, a, "slice", vm.NumVal(0), huge)); got != "1,2,3,1" {
		t.Fatalf("slice(0, 1e20) = %q, want 1,2,3,1", got)
	}
	if got := dump(t, v, call(t, v, a, "slice", negHuge)); got != "1,2,3,1" {
		t.Fatalf("slice(-1e20) = %q, want 1,2,3,1", got)
	}

	// Single indices out of range read undefined or throw.
	for _, idx := range []vm.Value{huge, negHuge} {
		if r := call(t, v, a, "at", idx); !r.IsUndef() {
			t.Fatalf("at(%v) = %v, want undefined", idx.Num, r)
		}
		_, err := v.CallMethod(a, "with", idx, vm.NumVal(0))
		wantErr(t, err, "Array.with index is out of range.")
	}

	// lastIndexOf searches everything from a huge start and nothing from a huge
	// negative one.
	if r := call(t, v, a, "lastIndexOf", vm.NumVal(1), huge); r.Num != 3 {
		t.Fatalf("lastIndexOf(1, 1e20) = %v, want 3", r.Num)
	}
	if r := call(t, v, a, "lastIndexOf", vm.NumVal(1), negHuge); r.Num != -1 {
		t.Fatalf("lastIndexOf(1, -1e20) = %v, want -1", r.Num)
	}
}
