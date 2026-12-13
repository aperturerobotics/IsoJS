package typed

import (
	"math"
	"testing"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

// tvm wraps a configured VM with small call helpers for table-style tests.
type tvm struct {
	t  *testing.T
	vm *runtime.VM
}

func newTVM(t *testing.T) *tvm { return &tvm{t: t, vm: setupVM()} }

func (h *tvm) nums(v runtime.Value) []float64 {
	// Read all numeric elements from a TypedArray for assertions.
	b := h.vm.Obj(v.Obj).BytesData
	out := make([]float64, b.Len)
	for i := 0; i < b.Len; i++ {
		out[i] = getElem(h.vm, b, i).Num
	}
	return out
}

func num(n float64) runtime.Value { return runtime.NumValue(n) }

func (h *tvm) ctor(name string, args ...runtime.Value) runtime.Value {
	h.t.Helper()
	v, err := h.vm.Construct(h.vm.GetGlobal(name), args)
	if err != nil {
		h.t.Fatalf("new %s failed: %v", name, err)
	}
	return v
}

func (h *tvm) try(recv runtime.Value, method string, args ...runtime.Value) (runtime.Value, error) {
	h.t.Helper()
	fn, err := h.vm.GetProp(recv.Obj, method)
	if err != nil {
		h.t.Fatalf("lookup %s failed: %v", method, err)
	}
	return h.vm.Call(fn, recv, args)
}

func (h *tvm) call(recv runtime.Value, method string, args ...runtime.Value) runtime.Value {
	h.t.Helper()
	v, err := h.try(recv, method, args...)
	if err != nil {
		h.t.Fatalf("%s failed: %v", method, err)
	}
	return v
}

func (h *tvm) fails(recv runtime.Value, method string, args ...runtime.Value) {
	h.t.Helper()
	if _, err := h.try(recv, method, args...); err == nil {
		h.t.Fatalf("expected %s to fail", method)
	}
}

func (h *tvm) join(arr runtime.Value) string {
	h.t.Helper()
	return h.call(arr, "join", runtime.StrValue(",")).Str
}

func (h *tvm) fn(f func(args []runtime.Value) runtime.Value) runtime.Value {
	return h.vm.NewNativeFn("cb", 3, func(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		return f(args), nil
	}, runtime.UndefValue())
}

func TestArrayBufferIsViewAndSlice(t *testing.T) {
	h := newTVM(t)
	ab := h.ctor("ArrayBuffer", num(8))
	abCtor := h.vm.GetGlobal("ArrayBuffer")
	dv := h.ctor("DataView", ab)
	u8 := h.ctor("Uint8Array", num(2))
	for _, c := range []struct {
		v    runtime.Value
		want bool
	}{{dv, true}, {u8, true}, {ab, false}, {num(1), false}} {
		if got := h.call(abCtor, "isView", c.v); got.Bool != c.want {
			t.Fatalf("isView = %v, want %v", got.Bool, c.want)
		}
	}

	// Negative and omitted bounds clamp relative to the length.
	s := h.call(ab, "slice", num(-3))
	if h.vm.Obj(s.Obj).BytesData.Len != 3 {
		t.Fatalf("slice(-3) length = %d", h.vm.Obj(s.Obj).BytesData.Len)
	}
	s = h.call(ab, "slice", num(6), num(2))
	if h.vm.Obj(s.Obj).BytesData.Len != 0 {
		t.Fatalf("slice(6,2) length = %d", h.vm.Obj(s.Obj).BytesData.Len)
	}
	s = h.call(ab, "slice")
	if h.vm.Obj(s.Obj).BytesData.Len != 8 {
		t.Fatalf("slice() length = %d", h.vm.Obj(s.Obj).BytesData.Len)
	}
	sliceFn, _ := h.vm.GetProp(ab.Obj, "slice")
	if _, err := h.vm.Call(sliceFn, u8, nil); err == nil {
		t.Fatal("expected ArrayBuffer.prototype.slice on a typed array to fail")
	}

	// Constructor validation.
	if _, err := h.vm.Call(abCtor, runtime.UndefValue(), []runtime.Value{num(1)}); err == nil {
		t.Fatal("expected ArrayBuffer without new to fail")
	}
	if _, err := h.vm.Construct(abCtor, []runtime.Value{num(-1)}); err == nil {
		t.Fatal("expected negative ArrayBuffer length to fail")
	}
	if _, ok := AsArrayBuffer(h.vm, num(1)); ok {
		t.Fatal("AsArrayBuffer accepted a number")
	}
	if _, ok := AsArrayBuffer(h.vm, u8); ok {
		t.Fatal("AsArrayBuffer accepted a typed array")
	}
	if _, ok := AsView(h.vm, ab); ok {
		t.Fatal("AsView accepted an ArrayBuffer")
	}
	if b, ok := AsView(h.vm, u8); !ok || b.Len != 2 {
		t.Fatalf("AsView(u8) = %+v, %v", b, ok)
	}
	if _, ok := AsView(h.vm, runtime.StrValue("x")); ok {
		t.Fatal("AsView accepted a string")
	}
}

func TestDataViewAllTypes(t *testing.T) {
	h := newTVM(t)
	ab := h.ctor("ArrayBuffer", num(16))
	dv := h.ctor("DataView", ab)
	cases := []struct {
		name string
		in   float64
		want float64
	}{
		{"Int8", -5, -5},
		{"Uint8", 300, 44},
		{"Int16", -1234, -1234},
		{"Uint16", 0xBEEF, 0xBEEF},
		{"Int32", -123456, -123456},
		{"Uint32", 0xDEADBEEF, 0xDEADBEEF},
		{"Float32", 1.5, 1.5},
		{"Float64", 3.141592653589793, 3.141592653589793},
	}
	for _, c := range cases {
		for _, le := range []bool{false, true} {
			h.call(dv, "set"+c.name, num(0), num(c.in), runtime.BoolValue(le))
			got := h.call(dv, "get"+c.name, num(0), runtime.BoolValue(le))
			if got.Num != c.want {
				t.Fatalf("%s le=%v: got %v, want %v", c.name, le, got.Num, c.want)
			}
		}
		// Out-of-bounds reads and writes throw RangeError.
		h.fails(dv, "get"+c.name, num(16))
		h.fails(dv, "set"+c.name, num(16), num(1))
		h.fails(dv, "get"+c.name, num(-1))
	}

	// BigInt accessors round-trip and reject plain numbers.
	for _, name := range []string{"BigInt64", "BigUint64"} {
		for _, le := range []bool{false, true} {
			h.call(dv, "set"+name, num(8), runtime.BigValue(runtime.NewBigNum(1234567)), runtime.BoolValue(le))
			got := h.call(dv, "get"+name, num(8), runtime.BoolValue(le))
			if got.Kind != runtime.KindBig || got.Big.Value.Int64() != 1234567 {
				t.Fatalf("%s le=%v: got %+v", name, le, got)
			}
		}
		h.fails(dv, "set"+name, num(0), num(1))
		h.fails(dv, "get"+name, num(12))
	}
	h.call(dv, "setBigInt64", num(0), runtime.BigValue(runtime.NewBigNum(-2)))
	if got := h.call(dv, "getBigInt64", num(0)); got.Big.Value.Int64() != -2 {
		t.Fatalf("getBigInt64 = %v", got.Big.Value)
	}

	// Big-endian layout is observable byte by byte.
	h.call(dv, "setUint32", num(0), num(0x01020304))
	if b := h.call(dv, "getUint8", num(0)); b.Num != 1 {
		t.Fatalf("big-endian first byte = %v", b.Num)
	}
	h.call(dv, "setUint32", num(0), num(0x01020304), runtime.BoolValue(true))
	if b := h.call(dv, "getUint8", num(0)); b.Num != 4 {
		t.Fatalf("little-endian first byte = %v", b.Num)
	}

	// Offset/length views and constructor errors.
	sub := h.ctor("DataView", ab, num(4), num(4))
	h.call(sub, "setInt8", num(0), num(7))
	if got := h.call(dv, "getInt8", num(4)); got.Num != 7 {
		t.Fatalf("offset view write not visible: %v", got.Num)
	}
	h.fails(sub, "getInt32", num(1))
	dvCtor := h.vm.GetGlobal("DataView")
	for _, args := range [][]runtime.Value{
		{num(1)},
		{ab, num(20)},
		{ab, num(8), num(20)},
		{ab, num(-1)},
	} {
		if _, err := h.vm.Construct(dvCtor, args); err == nil {
			t.Fatalf("expected new DataView(%v) to fail", args)
		}
	}
	if _, err := h.vm.Call(dvCtor, runtime.UndefValue(), []runtime.Value{ab}); err == nil {
		t.Fatal("expected DataView without new to fail")
	}
	getFn, _ := h.vm.GetProp(dv.Obj, "getInt8")
	if _, err := h.vm.Call(getFn, ab, []runtime.Value{num(0)}); err == nil {
		t.Fatal("expected getInt8 on non-DataView to fail")
	}
}

func TestTypedArrayConstructors(t *testing.T) {
	h := newTVM(t)
	if got := h.join(h.ctor("Int16Array", num(3))); got != "0,0,0" {
		t.Fatalf("new Int16Array(3) = %q", got)
	}
	if got := h.join(h.ctor("Int8Array")); got != "" {
		t.Fatalf("new Int8Array() = %q", got)
	}
	src := h.vm.NewArray([]runtime.Value{num(1), num(-2), num(3.7)})
	if got := h.join(h.ctor("Int32Array", src)); got != "1,-2,3" {
		t.Fatalf("Int32Array from array = %q", got)
	}
	if got := h.join(h.ctor("Float64Array", h.ctor("Uint8Array", src))); got != "1,254,3" {
		t.Fatalf("Float64Array from typed array = %q", got)
	}
	ab := h.ctor("ArrayBuffer", num(8))
	view := h.ctor("Uint16Array", ab, num(2), num(2))
	h.call(view, "fill", num(9))
	if got := h.join(h.ctor("Uint8Array", ab)); got != "0,0,9,0,9,0,0,0" {
		t.Fatalf("buffer view writes = %q", got)
	}
	if got := h.join(h.ctor("Uint16Array", ab, num(4))); got != "9,0" {
		t.Fatalf("Uint16Array(ab, 4) = %q", got)
	}
	for _, args := range [][]runtime.Value{{num(-1)}, {ab, num(1)}, {ab, num(2), num(10)}} {
		if _, err := h.vm.Construct(h.vm.GetGlobal("Uint16Array"), args); err == nil {
			t.Fatalf("expected new Uint16Array(%v) to fail", args)
		}
	}
	if _, err := h.vm.Call(h.vm.GetGlobal("Uint8Array"), runtime.UndefValue(), nil); err == nil {
		t.Fatal("expected Uint8Array without new to fail")
	}

	// from (with and without mapFn) and of.
	u8Ctor := h.vm.GetGlobal("Uint8Array")
	double := h.fn(func(a []runtime.Value) runtime.Value { return num(a[0].Num * 2) })
	if got := h.join(h.call(u8Ctor, "from", src, double)); got != "2,252,7" {
		t.Fatalf("Uint8Array.from(mapFn) = %q", got)
	}
	if got := h.join(h.call(u8Ctor, "from", src)); got != "1,254,3" {
		t.Fatalf("Uint8Array.from = %q", got)
	}
	h.fails(u8Ctor, "from", src, num(1))
	if got := h.join(h.call(h.vm.GetGlobal("Float32Array"), "of", num(0.5), num(2))); got != "0.5,2" {
		t.Fatalf("Float32Array.of = %q", got)
	}
	big := h.call(h.vm.GetGlobal("BigInt64Array"), "of", runtime.BigValue(runtime.NewBigNum(-3)))
	if got := h.join(big); got != "-3" {
		t.Fatalf("BigInt64Array.of = %q", got)
	}
	h.fails(h.vm.GetGlobal("BigUint64Array"), "of", num(1))
	if v := h.call(big, "at", num(0)); v.Kind != runtime.KindBig {
		t.Fatalf("BigInt64Array.at kind = %v", v.Kind)
	}
}

func TestTypedArrayPrototypeMethods(t *testing.T) {
	h := newTVM(t)
	mk := func(vals ...float64) runtime.Value {
		items := make([]runtime.Value, len(vals))
		for i, v := range vals {
			items[i] = num(v)
		}
		return h.ctor("Int16Array", h.vm.NewArray(items))
	}
	a := mk(5, 1, 4, 2, 3)

	if got := h.join(h.call(a, "subarray", num(1), num(-1))); got != "1,4,2" {
		t.Fatalf("subarray = %q", got)
	}
	sub := h.call(a, "subarray", num(2))
	h.call(sub, "fill", num(0), num(0), num(1))
	if got := h.join(a); got != "5,1,0,2,3" {
		t.Fatalf("subarray shares storage: %q", got)
	}
	h.call(sub, "fill", num(4), num(0), num(1))
	cp := h.call(a, "slice", num(-2))
	h.call(cp, "fill", num(7))
	if got := h.join(a); got != "5,1,4,2,3" {
		t.Fatalf("slice copies: %q", got)
	}
	if got := h.join(cp); got != "7,7" {
		t.Fatalf("filled slice = %q", got)
	}

	// set from array and typed array, with offsets and range errors.
	b := mk(0, 0, 0, 0)
	h.call(b, "set", h.vm.NewArray([]runtime.Value{num(1), num(2)}), num(1))
	h.call(b, "set", mk(9))
	if got := h.join(b); got != "9,1,2,0" {
		t.Fatalf("set = %q", got)
	}
	h.fails(b, "set", mk(1, 2, 3), num(2))
	h.fails(b, "set", h.vm.NewArray([]runtime.Value{num(1)}), num(-1))

	// copyWithin, at, with, toReversed, toSorted.
	c := mk(1, 2, 3, 4, 5)
	h.call(c, "copyWithin", num(0), num(3))
	if got := h.join(c); got != "4,5,3,4,5" {
		t.Fatalf("copyWithin = %q", got)
	}
	h.call(c, "copyWithin", num(1), num(0), num(2))
	if got := h.join(c); got != "4,4,5,4,5" {
		t.Fatalf("copyWithin(1,0,2) = %q", got)
	}
	if v := h.call(c, "at", num(-1)); v.Num != 5 {
		t.Fatalf("at(-1) = %v", v.Num)
	}
	if v := h.call(c, "at", num(10)); v.Kind != runtime.KindUndef {
		t.Fatalf("at(10) = %+v", v)
	}
	if got := h.join(h.call(c, "with", num(0), num(8))); got != "8,4,5,4,5" {
		t.Fatalf("with = %q", got)
	}
	h.fails(c, "with", num(9), num(1))
	if got := h.join(h.call(c, "toReversed")); got != "5,4,5,4,4" {
		t.Fatalf("toReversed = %q", got)
	}
	if got := h.join(h.call(c, "toSorted")); got != "4,4,4,5,5" {
		t.Fatalf("toSorted = %q", got)
	}

	// indexOf / lastIndexOf / includes, including fromIndex.
	d := mk(1, 2, 3, 2, 1)
	checks := []struct {
		method string
		args   []runtime.Value
		want   float64
	}{
		{"indexOf", []runtime.Value{num(2)}, 1},
		{"indexOf", []runtime.Value{num(2), num(2)}, 3},
		{"indexOf", []runtime.Value{num(2), num(-1)}, -1},
		{"indexOf", []runtime.Value{num(9)}, -1},
		{"lastIndexOf", []runtime.Value{num(2)}, 3},
		{"lastIndexOf", []runtime.Value{num(2), num(2)}, 1},
		{"lastIndexOf", []runtime.Value{num(1), num(-5)}, 0},
		{"lastIndexOf", []runtime.Value{num(7)}, -1},
	}
	for _, c := range checks {
		if got := h.call(d, c.method, c.args...); got.Num != c.want {
			t.Fatalf("%s(%v) = %v, want %v", c.method, c.args, got.Num, c.want)
		}
	}
	if got := h.call(d, "includes", num(3), num(3)); got.Bool {
		t.Fatal("includes(3, 3) should be false")
	}
	if got := h.call(mk(), "includes", num(0)); got.Bool {
		t.Fatal("empty includes should be false")
	}

	// join default separator, toString, reverse, sort with comparator.
	if got := h.call(d, "join").Str; got != "1,2,3,2,1" {
		t.Fatalf("join() = %q", got)
	}
	if got := h.call(d, "toString").Str; got != "1,2,3,2,1" {
		t.Fatalf("toString = %q", got)
	}
	e := mk(3, 1, 2)
	h.call(e, "reverse")
	if got := h.join(e); got != "2,1,3" {
		t.Fatalf("reverse = %q", got)
	}
	desc := h.fn(func(a []runtime.Value) runtime.Value { return num(a[1].Num - a[0].Num) })
	h.call(e, "sort", desc)
	if got := h.join(e); got != "3,2,1" {
		t.Fatalf("sort(desc) = %q", got)
	}
	h.fails(e, "sort", num(1))

	// Iteration helpers.
	even := h.fn(func(a []runtime.Value) runtime.Value { return runtime.BoolValue(int(a[0].Num)%2 == 0) })
	big := h.fn(func(a []runtime.Value) runtime.Value { return runtime.BoolValue(a[0].Num > 10) })
	sq := h.fn(func(a []runtime.Value) runtime.Value { return num(a[0].Num * a[0].Num) })
	f := mk(1, 2, 3, 4)
	if got := h.join(h.call(f, "map", sq)); got != "1,4,9,16" {
		t.Fatalf("map = %q", got)
	}
	if got := h.join(h.call(f, "filter", even)); got != "2,4" {
		t.Fatalf("filter = %q", got)
	}
	if got := h.call(f, "find", even); got.Num != 2 {
		t.Fatalf("find = %v", got.Num)
	}
	if got := h.call(f, "find", big); got.Kind != runtime.KindUndef {
		t.Fatalf("find(none) = %+v", got)
	}
	if got := h.call(f, "findIndex", even); got.Num != 1 {
		t.Fatalf("findIndex = %v", got.Num)
	}
	if got := h.call(f, "findIndex", big); got.Num != -1 {
		t.Fatalf("findIndex(none) = %v", got.Num)
	}
	if got := h.call(f, "findLast", even); got.Num != 4 {
		t.Fatalf("findLast = %v", got.Num)
	}
	if got := h.call(f, "findLast", big); got.Kind != runtime.KindUndef {
		t.Fatalf("findLast(none) = %+v", got)
	}
	if got := h.call(f, "findLastIndex", even); got.Num != 3 {
		t.Fatalf("findLastIndex = %v", got.Num)
	}
	if got := h.call(f, "findLastIndex", big); got.Num != -1 {
		t.Fatalf("findLastIndex(none) = %v", got.Num)
	}
	if got := h.call(f, "some", even); !got.Bool {
		t.Fatal("some(even) = false")
	}
	if got := h.call(f, "some", big); got.Bool {
		t.Fatal("some(big) = true")
	}
	if got := h.call(f, "every", even); got.Bool {
		t.Fatal("every(even) = true")
	}
	if got := h.call(f, "every", h.fn(func([]runtime.Value) runtime.Value { return runtime.BoolValue(true) })); !got.Bool {
		t.Fatal("every(true) = false")
	}
	sum := 0.0
	h.call(f, "forEach", h.fn(func(a []runtime.Value) runtime.Value { sum += a[0].Num; return runtime.UndefValue() }))
	if sum != 10 {
		t.Fatalf("forEach sum = %v", sum)
	}
	cat := h.fn(func(a []runtime.Value) runtime.Value { return num(a[0].Num*10 + a[1].Num) })
	if got := h.call(f, "reduce", cat); got.Num != 1234 {
		t.Fatalf("reduce = %v", got.Num)
	}
	if got := h.call(f, "reduceRight", cat); got.Num != 4321 {
		t.Fatalf("reduceRight = %v", got.Num)
	}
	if got := h.call(f, "reduceRight", cat, num(0)); got.Num != 4321 {
		t.Fatalf("reduceRight(init) = %v", got.Num)
	}
	h.fails(mk(), "reduce", cat)
	h.fails(mk(), "reduceRight", cat)
	for _, m := range []string{"map", "filter", "find", "findIndex", "findLast", "findLastIndex", "some", "every", "forEach", "reduce"} {
		h.fails(f, m, num(1))
	}

	// Iterators.
	for _, m := range []string{"keys", "values", "entries"} {
		if it := h.call(f, m); it.Kind != runtime.KindObj {
			t.Fatalf("%s() = %+v", m, it)
		}
	}

	// Methods reject non-typed receivers.
	joinFn, _ := h.vm.GetProp(f.Obj, "join")
	if _, err := h.vm.Call(joinFn, h.vm.NewArray(nil), nil); err == nil {
		t.Fatal("expected join on a plain array to fail")
	}
}

func TestTypedEdgeCasesAndErrorPaths(t *testing.T) {
	// Exercise overflow-safe index clamping, sorting special values, and error paths.
	h := newTVM(t)
	ab := h.ctor("ArrayBuffer", num(8))
	f64 := h.ctor("Float64Array", h.vm.NewArray([]runtime.Value{
		num(math.NaN()), num(0), num(math.Copysign(0, -1)), num(-2), num(3),
	}))
	h.call(f64, "sort")
	vals := h.nums(f64)
	if vals[0] != -2 || !math.Signbit(vals[1]) || math.Signbit(vals[2]) || vals[3] != 3 || !math.IsNaN(vals[4]) {
		t.Fatalf("Float64Array.sort special values = %v", vals)
	}

	// BigInt64Array default numeric sort and search methods.
	b64 := h.ctor("BigInt64Array", h.vm.NewArray([]runtime.Value{
		runtime.BigValue(runtime.NewBigNum(30)),
		runtime.BigValue(runtime.NewBigNum(-5)),
		runtime.BigValue(runtime.NewBigNum(10)),
	}))
	h.call(b64, "sort")
	if got := h.call(b64, "at", num(0)); got.Big.Value.Int64() != -5 {
		t.Fatalf("BigInt64Array.sort[0] = %+v", got)
	}
	if got := h.call(b64, "indexOf", runtime.BigValue(runtime.NewBigNum(10))); got.Num != 1 {
		t.Fatalf("BigInt64Array.indexOf = %+v", got)
	}
	if got := h.call(b64, "lastIndexOf", runtime.BigValue(runtime.NewBigNum(30)), num(-1)); got.Num != 2 {
		t.Fatalf("BigInt64Array.lastIndexOf = %+v", got)
	}
	if got := h.call(b64, "includes", runtime.BigValue(runtime.NewBigNum(-5))); !got.Bool {
		t.Fatalf("BigInt64Array.includes = %+v", got)
	}

	// Slice and copyWithin with huge and negative indices do not overflow.
	u8 := h.ctor("Uint8Array", h.vm.NewArray([]runtime.Value{num(1), num(2), num(3), num(4)}))
	sliced := h.call(u8, "slice", num(-1e25), num(1e25))
	if len(h.nums(sliced)) != 4 {
		t.Fatalf("slice huge bounds = %v", h.nums(sliced))
	}
	h.call(u8, "copyWithin", num(-2), num(0), num(2))
	if got := h.nums(u8); got[2] != 1 || got[3] != 2 {
		t.Fatalf("copyWithin negative target = %v", got)
	}

	// FromBuffer alignment, start-past-end, and length overflow checks.
	if _, err := FromBuffer(h.vm, runtime.ElemInt32, ab.Obj, num(2), runtime.UndefValue()); err == nil {
		t.Fatal("FromBuffer unaligned offset should fail")
	}
	if _, err := FromBuffer(h.vm, runtime.ElemInt32, ab.Obj, num(12), runtime.UndefValue()); err == nil {
		t.Fatal("FromBuffer offset > total should fail")
	}
	if _, err := FromBuffer(h.vm, runtime.ElemInt32, ab.Obj, num(0), num(1e20)); err == nil {
		t.Fatal("FromBuffer huge length should fail")
	}
	oddBuf := h.ctor("ArrayBuffer", num(5))
	if _, err := FromBuffer(h.vm, runtime.ElemInt32, oddBuf.Obj, num(0), runtime.UndefValue()); err == nil {
		t.Fatal("FromBuffer unaligned byteLength should fail")
	}

	// Comparator error propagation in sort/toSorted and invalid receiver checks.
	boom := h.vm.NewNativeFn("boom", 2, func(vm *runtime.VM, _ runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		return runtime.UndefValue(), vm.TypeError("cmp boom")
	}, runtime.UndefValue())
	h.fails(u8, "sort", boom)
	h.fails(u8, "toSorted", boom)
	h.fails(u8, "with", num(99), num(1))
	h.fails(u8, "with", num(-99), num(1))
	if got := h.call(u8, "with", num(-1), num(9)); h.nums(got)[3] != 9 {
		t.Fatalf("with(-1, 9) = %v", h.nums(got))
	}

	// TypedArray.prototype.set from another TypedArray and out-of-bounds checks.
	src := h.ctor("Uint8Array", h.vm.NewArray([]runtime.Value{num(7), num(8)}))
	h.call(u8, "set", src, num(1))
	if got := h.nums(u8); got[1] != 7 || got[2] != 8 {
		t.Fatalf("set(typed, 1) = %v", got)
	}
	h.fails(u8, "set", src, num(10))
	h.fails(u8, "set", src, num(-1))
}
