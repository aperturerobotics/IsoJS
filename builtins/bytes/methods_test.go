package bytes

import (
	"math"
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func invokeMethod(t *testing.T, m *vm.VM, recv vm.Value, name string, args ...vm.Value) vm.Value {
	// Look up and invoke a named method on recv, failing the test on error.
	t.Helper()
	fn := m.GetObj(recv.Obj, m.Atoms.Intern(name))
	if !m.IsCallable(fn) {
		t.Fatalf("method %q is not callable", name)
	}
	res, err := m.Invoke(fn, recv, args)
	if err != nil {
		t.Fatalf("%s failed: %v", name, err)
	}
	return res
}

func invokeMethodErr(t *testing.T, m *vm.VM, recv vm.Value, name string, args ...vm.Value) error {
	// Look up and invoke a named method on recv, requiring an error.
	t.Helper()
	fn := m.GetObj(recv.Obj, m.Atoms.Intern(name))
	if !m.IsCallable(fn) {
		t.Fatalf("method %q is not callable", name)
	}
	_, err := m.Invoke(fn, recv, args)
	if err == nil {
		t.Fatalf("%s expected error, got nil", name)
	}
	return err
}

func TestTypedArrayFromAndOf(t *testing.T) {
	// Verify static from() and of() on Uint8Array and Float64Array.
	m := vm.NewDefault()
	Setup(m)
	u8Ctor := m.GetGlobal("Uint8Array")

	arr := invokeMethod(t, m, u8Ctor, "of", vm.NumVal(10), vm.NumVal(20), vm.NumVal(300))
	if JoinNums(m, BytesRef(m, arr.Obj), ",") != "10,20,44" {
		t.Fatalf("Uint8Array.of = %q", JoinNums(m, BytesRef(m, arr.Obj), ","))
	}

	// Verify from() with array-like, typed array, string, and mapFn.
	fromTyped := invokeMethod(t, m, u8Ctor, "from", arr)
	if JoinNums(m, BytesRef(m, fromTyped.Obj), ",") != "10,20,44" {
		t.Fatalf("Uint8Array.from(typed) = %q", JoinNums(m, BytesRef(m, fromTyped.Obj), ","))
	}
	doubleFn := m.NativeFunction("dbl", 2, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.NumVal(args[0].Num * 2), nil
	}, vm.Undef())
	mapped := invokeMethod(t, m, u8Ctor, "from", m.NewArray([]vm.Value{vm.NumVal(1), vm.NumVal(2), vm.NumVal(3)}), doubleFn)
	if JoinNums(m, BytesRef(m, mapped.Obj), ",") != "2,4,6" {
		t.Fatalf("Uint8Array.from(arr, mapFn) = %q", JoinNums(m, BytesRef(m, mapped.Obj), ","))
	}

	like := m.NewPlain()
	m.Define(like, m.Atoms.Intern("length"), vm.NumVal(2))
	m.Define(like, m.Atoms.Intern("0"), vm.NumVal(7))
	m.Define(like, m.Atoms.Intern("1"), vm.NumVal(8))
	fromLike := invokeMethod(t, m, u8Ctor, "from", vm.ObjVal(like))
	if JoinNums(m, BytesRef(m, fromLike.Obj), ",") != "7,8" {
		t.Fatalf("Uint8Array.from(arrayLike) = %q", JoinNums(m, BytesRef(m, fromLike.Obj), ","))
	}

	fromStr := invokeMethod(t, m, u8Ctor, "from", m.StrVal("123"))
	if JoinNums(m, BytesRef(m, fromStr.Obj), ",") != "1,2,3" {
		t.Fatalf("Uint8Array.from(string) = %q", JoinNums(m, BytesRef(m, fromStr.Obj), ","))
	}
	invokeMethodErr(t, m, u8Ctor, "from", vm.NullVal())
	invokeMethodErr(t, m, u8Ctor, "from", arr, vm.NumVal(123))
}

func TestTypedArrayMutationAndSearchMethods(t *testing.T) {
	// Verify at, set, reverse, toReversed, sort, toSorted, with, copyWithin, indexOf, lastIndexOf, includes, toString.
	m := vm.NewDefault()
	Setup(m)
	u8Ctor := m.GetGlobal("Uint8Array")
	arr := invokeMethod(t, m, u8Ctor, "of", vm.NumVal(3), vm.NumVal(1), vm.NumVal(2), vm.NumVal(1))

	if v := invokeMethod(t, m, arr, "at", vm.NumVal(-1)); v.Num != 1 {
		t.Fatalf("at(-1) = %v, want 1", v.Num)
	}
	if v := invokeMethod(t, m, arr, "at", vm.NumVal(99)); v.Kind != vm.KindUndef {
		t.Fatalf("at(99) = %v, want undefined", v)
	}

	if v := invokeMethod(t, m, arr, "indexOf", vm.NumVal(1)); v.Num != 1 {
		t.Fatalf("indexOf(1) = %v, want 1", v.Num)
	}
	if v := invokeMethod(t, m, arr, "lastIndexOf", vm.NumVal(1)); v.Num != 3 {
		t.Fatalf("lastIndexOf(1) = %v, want 3", v.Num)
	}
	if v := invokeMethod(t, m, arr, "lastIndexOf", vm.NumVal(1), vm.NumVal(2)); v.Num != 1 {
		t.Fatalf("lastIndexOf(1, 2) = %v, want 1", v.Num)
	}
	if v := invokeMethod(t, m, arr, "includes", vm.NumVal(2)); !v.Bool {
		t.Fatal("includes(2) = false, want true")
	}

	// Verify Float64Array includes(NaN) and sort order (-0 < +0, NaN at end).
	f64Ctor := m.GetGlobal("Float64Array")
	farr := invokeMethod(t, m, f64Ctor, "of", vm.NumVal(math.NaN()), vm.NumVal(0), vm.NumVal(math.Copysign(0, -1)), vm.NumVal(-2))
	if v := invokeMethod(t, m, farr, "includes", vm.NumVal(math.NaN())); !v.Bool {
		t.Fatal("Float64Array.includes(NaN) = false, want true")
	}
	sorted := invokeMethod(t, m, farr, "toSorted")
	sb := BytesRef(m, sorted.Obj)
	if sb.Num(m, 0) != -2 || !math.Signbit(sb.Num(m, 1)) || math.Signbit(sb.Num(m, 2)) || !math.IsNaN(sb.Num(m, 3)) {
		t.Fatalf("unexpected Float64Array.toSorted: %v", sb.Nums(m))
	}

	// Verify reverse, toReversed, with, copyWithin, set, sort with comparator, and toString.
	rev := invokeMethod(t, m, arr, "toReversed")
	if m.Text(invokeMethod(t, m, rev, "toString").Str) != "1,2,1,3" {
		t.Fatalf("toReversed = %q", m.Text(invokeMethod(t, m, rev, "toString").Str))
	}
	withVal := invokeMethod(t, m, arr, "with", vm.NumVal(-2), vm.NumVal(9))
	if m.Text(invokeMethod(t, m, withVal, "toString").Str) != "3,1,9,1" {
		t.Fatalf("with(-2, 9) = %q", m.Text(invokeMethod(t, m, withVal, "toString").Str))
	}
	invokeMethodErr(t, m, arr, "with", vm.NumVal(10), vm.NumVal(0))

	invokeMethod(t, m, arr, "reverse")
	if m.Text(invokeMethod(t, m, arr, "toString").Str) != "1,2,1,3" {
		t.Fatalf("reverse = %q", m.Text(invokeMethod(t, m, arr, "toString").Str))
	}
	descFn := m.NativeFunction("desc", 2, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.NumVal(args[1].Num - args[0].Num), nil
	}, vm.Undef())
	invokeMethod(t, m, arr, "sort", descFn)
	if m.Text(invokeMethod(t, m, arr, "toString").Str) != "3,2,1,1" {
		t.Fatalf("sort(desc) = %q", m.Text(invokeMethod(t, m, arr, "toString").Str))
	}

	invokeMethod(t, m, arr, "copyWithin", vm.NumVal(1), vm.NumVal(0), vm.NumVal(2))
	if m.Text(invokeMethod(t, m, arr, "toString").Str) != "3,3,2,1" {
		t.Fatalf("copyWithin = %q", m.Text(invokeMethod(t, m, arr, "toString").Str))
	}
	invokeMethod(t, m, arr, "set", m.NewArray([]vm.Value{vm.NumVal(8), vm.NumVal(9)}), vm.NumVal(2))
	if m.Text(invokeMethod(t, m, arr, "toString").Str) != "3,3,8,9" {
		t.Fatalf("set = %q", m.Text(invokeMethod(t, m, arr, "toString").Str))
	}
	invokeMethodErr(t, m, arr, "set", arr, vm.NumVal(1))
}

func TestTypedArrayIterationAndHigherOrderMethods(t *testing.T) {
	// Verify keys, values, entries, map, filter, forEach, some, every, find*, reduce*.
	m := vm.NewDefault()
	Setup(m)
	u8Ctor := m.GetGlobal("Uint8Array")
	arr := invokeMethod(t, m, u8Ctor, "of", vm.NumVal(1), vm.NumVal(2), vm.NumVal(3), vm.NumVal(4))

	// Drain values() iterator and verify [Symbol.iterator]() returns itself.
	it := invokeMethod(t, m, arr, "values")
	symIt := m.GetObj(it.Obj, vm.SymIterator)
	self, err := m.Invoke(symIt, it, nil)
	if err != nil || self.Obj != it.Obj {
		t.Fatalf("iterator [Symbol.iterator] mismatch: %v, err=%v", self, err)
	}
	var vals []float64
	for {
		step := invokeMethod(t, m, it, "next")
		if m.GetObj(step.Obj, m.Atoms.Intern("done")).Bool {
			break
		}
		vals = append(vals, m.GetObj(step.Obj, m.Atoms.Intern("value")).Num)
	}
	if len(vals) != 4 || vals[0] != 1 || vals[3] != 4 {
		t.Fatalf("values iterator yielded %v", vals)
	}

	// Verify map, filter, forEach, some, every.
	inc := m.NativeFunction("inc", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.NumVal(args[0].Num + 10), nil
	}, vm.Undef())
	mapped := invokeMethod(t, m, arr, "map", inc)
	if m.Text(invokeMethod(t, m, mapped, "toString").Str) != "11,12,13,14" {
		t.Fatalf("map = %q", m.Text(invokeMethod(t, m, mapped, "toString").Str))
	}

	isEven := m.NativeFunction("even", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.BoolVal(int(args[0].Num)%2 == 0), nil
	}, vm.Undef())
	filtered := invokeMethod(t, m, arr, "filter", isEven)
	if m.Text(invokeMethod(t, m, filtered, "toString").Str) != "2,4" {
		t.Fatalf("filter = %q", m.Text(invokeMethod(t, m, filtered, "toString").Str))
	}

	sum := 0.0
	addSum := m.NativeFunction("sum", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		sum += args[0].Num
		return vm.Undef(), nil
	}, vm.Undef())
	invokeMethod(t, m, arr, "forEach", addSum)
	if sum != 10 {
		t.Fatalf("forEach sum = %v, want 10", sum)
	}
	if !invokeMethod(t, m, arr, "some", isEven).Bool {
		t.Fatal("some(isEven) = false, want true")
	}
	if invokeMethod(t, m, arr, "every", isEven).Bool {
		t.Fatal("every(isEven) = true, want false")
	}

	// Verify find, findIndex, findLast, findLastIndex, reduce, reduceRight.
	if v := invokeMethod(t, m, arr, "find", isEven); v.Num != 2 {
		t.Fatalf("find = %v, want 2", v.Num)
	}
	if v := invokeMethod(t, m, arr, "findIndex", isEven); v.Num != 1 {
		t.Fatalf("findIndex = %v, want 1", v.Num)
	}
	if v := invokeMethod(t, m, arr, "findLast", isEven); v.Num != 4 {
		t.Fatalf("findLast = %v, want 4", v.Num)
	}
	if v := invokeMethod(t, m, arr, "findLastIndex", isEven); v.Num != 3 {
		t.Fatalf("findLastIndex = %v, want 3", v.Num)
	}

	combine := m.NativeFunction("comb", 2, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.NumVal(args[0].Num*10 + args[1].Num), nil
	}, vm.Undef())
	if v := invokeMethod(t, m, arr, "reduce", combine); v.Num != 1234 {
		t.Fatalf("reduce = %v, want 1234", v.Num)
	}
	if v := invokeMethod(t, m, arr, "reduceRight", combine, vm.NumVal(0)); v.Num != 4321 {
		t.Fatalf("reduceRight = %v, want 4321", v.Num)
	}
}

func TestUint8ArrayBase64HexAndEncodeInto(t *testing.T) {
	// Verify Uint8Array.fromBase64, fromHex, toBase64, toHex, setFromBase64, setFromHex.
	m := vm.NewDefault()
	Setup(m)
	u8Ctor := m.GetGlobal("Uint8Array")

	b64 := invokeMethod(t, m, u8Ctor, "fromBase64", m.StrVal("SGVsbG8="))
	if string(BytesRef(m, b64.Obj).Data(m)) != "Hello" {
		t.Fatalf("fromBase64 = %q", string(BytesRef(m, b64.Obj).Data(m)))
	}
	if got := m.Text(invokeMethod(t, m, b64, "toBase64").Str); got != "SGVsbG8=" {
		t.Fatalf("toBase64 = %q", got)
	}
	opts := m.NewPlain()
	m.Define(opts, m.Atoms.Intern("alphabet"), m.StrVal("base64url"))
	m.Define(opts, m.Atoms.Intern("omitPadding"), vm.BoolVal(true))
	if got := m.Text(invokeMethod(t, m, b64, "toBase64", vm.ObjVal(opts)).Str); got != "SGVsbG8" {
		t.Fatalf("toBase64(url, omitPadding) = %q", got)
	}

	hx := invokeMethod(t, m, u8Ctor, "fromHex", m.StrVal("deadBEEF"))
	if got := m.Text(invokeMethod(t, m, hx, "toHex").Str); got != "deadbeef" {
		t.Fatalf("toHex = %q", got)
	}
	invokeMethodErr(t, m, u8Ctor, "fromHex", m.StrVal("abc"))
	invokeMethodErr(t, m, u8Ctor, "fromHex", m.StrVal("zzzz"))

	// Verify setFromBase64 and setFromHex with capacity limit.
	dst := NewBytes(m, make([]byte, 3), false)
	rw := invokeMethod(t, m, dst, "setFromBase64", m.StrVal("SGVsbG8="))
	if m.GetObj(rw.Obj, m.Atoms.Intern("written")).Num != 3 {
		t.Fatalf("setFromBase64 written = %v, want 3", m.GetObj(rw.Obj, m.Atoms.Intern("written")).Num)
	}
	if string(BytesRef(m, dst.Obj).Data(m)) != "Hel" {
		t.Fatalf("setFromBase64 dst = %q, want Hel", string(BytesRef(m, dst.Obj).Data(m)))
	}

	dstHex := NewBytes(m, make([]byte, 2), false)
	rwHex := invokeMethod(t, m, dstHex, "setFromHex", m.StrVal("010203"))
	if m.GetObj(rwHex.Obj, m.Atoms.Intern("read")).Num != 4 || m.GetObj(rwHex.Obj, m.Atoms.Intern("written")).Num != 2 {
		t.Fatalf("setFromHex unexpected rw")
	}

	// Verify TextEncoder.encodeInto counts UTF-16 units read and UTF-8 bytes written.
	te, err := m.Invoke(m.GetGlobal("TextEncoder"), vm.UninitVal(), nil)
	if err != nil {
		t.Fatalf("new TextEncoder failed: %v", err)
	}
	encDst := NewBytes(m, make([]byte, 5), false)
	encRW := invokeMethod(t, m, te, "encodeInto", m.StrVal("a🚀b"), encDst)
	if m.GetObj(encRW.Obj, m.Atoms.Intern("read")).Num != 3 || m.GetObj(encRW.Obj, m.Atoms.Intern("written")).Num != 5 {
		t.Fatalf("encodeInto read=%v written=%v, want 3, 5",
			m.GetObj(encRW.Obj, m.Atoms.Intern("read")).Num,
			m.GetObj(encRW.Obj, m.Atoms.Intern("written")).Num)
	}

	// Verify TextDecoder accepts WHATWG UTF-8 alias labels.
	td, err := m.Invoke(m.GetGlobal("TextDecoder"), vm.UninitVal(), []vm.Value{m.StrVal("unicode-1-1-utf-8")})
	if err != nil {
		t.Fatalf("new TextDecoder(unicode-1-1-utf-8) failed: %v", err)
	}
	decoded := invokeMethod(t, m, td, "decode", encDst)
	if m.Text(decoded.Str) != "a🚀" {
		t.Fatalf("TextDecoder.decode = %q, want a🚀", m.Text(decoded.Str))
	}
}

func TestStorageMutAndTypedSetEdgeCases(t *testing.T) {
	// Verify StorageMut mutates backing storage in place and handles invalid IDs.
	m := vm.NewDefault()
	Setup(m)
	store := NewStorage(m, []byte{1, 2, 3, 4})
	mut := StorageMut(m, store)
	if len(mut) != 4 {
		t.Fatalf("StorageMut len = %d, want 4", len(mut))
	}
	mut[1] = 42
	if got := Storage(m, store); got[1] != 42 {
		t.Fatalf("Storage[1] = %d, want 42", got[1])
	}
	if StorageMut(m, vm.ID(999999)) != nil {
		t.Fatalf("StorageMut on invalid ID should return nil")
	}

	// Verify TypedArray.prototype.set across overlapping views and different types.
	u8Ctor := m.GetGlobal("Uint8Array")
	i16Ctor := m.GetGlobal("Int16Array")
	bi64Ctor := m.GetGlobal("BigInt64Array")
	arr := invokeMethod(t, m, u8Ctor, "of", vm.NumVal(1), vm.NumVal(2), vm.NumVal(3), vm.NumVal(4), vm.NumVal(5))
	sub := invokeMethod(t, m, arr, "subarray", vm.NumVal(0), vm.NumVal(3))

	// Overlapping forward copy within same buffer.
	invokeMethod(t, m, arr, "set", sub, vm.NumVal(2))
	if got := m.Text(invokeMethod(t, m, arr, "toString").Str); got != "1,2,1,2,3" {
		t.Fatalf("overlapping set = %q, want 1,2,1,2,3", got)
	}

	// Different-type numeric TypedArray source (Int16Array -> Uint8Array).
	src16 := invokeMethod(t, m, i16Ctor, "of", vm.NumVal(260), vm.NumVal(-1))
	invokeMethod(t, m, arr, "set", src16, vm.NumVal(1))
	if got := m.Text(invokeMethod(t, m, arr, "toString").Str); got != "1,4,255,2,3" {
		t.Fatalf("cross-type set = %q, want 1,4,255,2,3", got)
	}

	// BigInt64Array <-> Uint8Array mismatch must throw TypeError.
	bigArr := invokeMethod(t, m, bi64Ctor, "of", vm.BigVal(vm.BigSmall(10)), vm.BigVal(vm.BigSmall(20)))
	invokeMethodErr(t, m, arr, "set", bigArr)
	invokeMethodErr(t, m, bigArr, "set", src16)

	// Invalid offsets: negative, Infinity, and incompatible receiver.
	invokeMethodErr(t, m, arr, "set", sub, vm.NumVal(-1))
	invokeMethodErr(t, m, arr, "set", sub, vm.NumVal(math.Inf(1)))
	setFn := m.GetObj(arr.Obj, m.Atoms.Intern("set"))
	if _, err := m.Invoke(setFn, vm.ObjVal(m.NewPlain()), []vm.Value{sub}); err == nil {
		t.Fatalf("set on plain object should fail")
	}
}

func TestBase64ProposalOptionsAndEdgeCases(t *testing.T) {
	// Verify Uint8Array base64 proposal options: alphabet, omitPadding, lastChunkHandling, and errors.
	m := vm.NewDefault()
	Setup(m)
	u8Ctor := m.GetGlobal("Uint8Array")

	makeOpts := func(kv map[string]vm.Value) vm.Value {
		o := m.NewPlain()
		for k, v := range kv {
			m.Define(o, m.Atoms.Intern(k), v)
		}
		return vm.ObjVal(o)
	}

	// Encode with base64url and omitPadding.
	raw := invokeMethod(t, m, u8Ctor, "of", vm.NumVal(0xfb), vm.NumVal(0xff), vm.NumVal(0xfe), vm.NumVal(0x01))
	urlNoPad := invokeMethod(t, m, raw, "toBase64", makeOpts(map[string]vm.Value{
		"alphabet":    m.StrVal("base64url"),
		"omitPadding": vm.BoolVal(true),
	}))
	if got := m.Text(urlNoPad.Str); got != "-__-AQ" {
		t.Fatalf("toBase64(base64url, omitPadding) = %q, want -__-AQ", got)
	}

	// Decode base64url in loose mode (no padding).
	dec := invokeMethod(t, m, u8Ctor, "fromBase64", urlNoPad, makeOpts(map[string]vm.Value{
		"alphabet":          m.StrVal("base64url"),
		"lastChunkHandling": m.StrVal("loose"),
	}))
	if got := m.Text(invokeMethod(t, m, dec, "toString").Str); got != "251,255,254,1" {
		t.Fatalf("fromBase64(base64url, loose) = %q", got)
	}

	// Strict mode rejects missing padding and non-zero trailing bits.
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("AQ"), makeOpts(map[string]vm.Value{
		"lastChunkHandling": m.StrVal("strict"),
	}))
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("AB=="), makeOpts(map[string]vm.Value{
		"lastChunkHandling": m.StrVal("strict"),
	}))
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("AAB="), makeOpts(map[string]vm.Value{
		"lastChunkHandling": m.StrVal("strict"),
	}))

	// stop-before-partial stops cleanly before an incomplete trailing chunk.
	dst := invokeMethod(t, m, u8Ctor, "of", vm.NumVal(0), vm.NumVal(0), vm.NumVal(0), vm.NumVal(0))
	rw := invokeMethod(t, m, dst, "setFromBase64", m.StrVal("AAAAAQ"), makeOpts(map[string]vm.Value{
		"lastChunkHandling": m.StrVal("stop-before-partial"),
	}))
	if m.GetObj(rw.Obj, m.Atoms.Intern("read")).Num != 4 || m.GetObj(rw.Obj, m.Atoms.Intern("written")).Num != 3 {
		t.Fatalf("stop-before-partial read=%v written=%v, want 4, 3",
			m.GetObj(rw.Obj, m.Atoms.Intern("read")).Num,
			m.GetObj(rw.Obj, m.Atoms.Intern("written")).Num)
	}

	// Small destination buffer stops before overflowing maxBytes.
	smallDst := invokeMethod(t, m, u8Ctor, "of", vm.NumVal(0), vm.NumVal(0))
	rwSmall := invokeMethod(t, m, smallDst, "setFromBase64", m.StrVal("AAAAAQ=="))
	if m.GetObj(rwSmall.Obj, m.Atoms.Intern("written")).Num != 0 {
		t.Fatalf("small dst written=%v, want 0", m.GetObj(rwSmall.Obj, m.Atoms.Intern("written")).Num)
	}

	// Invalid option types and enum values throw TypeError.
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("AAAA"), vm.NumVal(123))
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("AAAA"), makeOpts(map[string]vm.Value{
		"alphabet": m.StrVal("invalid"),
	}))
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("AAAA"), makeOpts(map[string]vm.Value{
		"alphabet": vm.NumVal(1),
	}))
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("AAAA"), makeOpts(map[string]vm.Value{
		"lastChunkHandling": m.StrVal("bad"),
	}))
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("AAAA"), makeOpts(map[string]vm.Value{
		"lastChunkHandling": vm.NumVal(1),
	}))

	// Malformed base64 padding and characters throw SyntaxError.
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("A"))
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("A==="))
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("AQ=A"))
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("AQ==A"))
	invokeMethodErr(t, m, u8Ctor, "fromBase64", m.StrVal("@@@@"))
}

func TestTypedArraySearchAndSortEdgeCases(t *testing.T) {
	// Verify indexOf, lastIndexOf, includes, and sort/toSorted with NaN, -0, BigInt, and comparators.
	m := vm.NewDefault()
	Setup(m)
	f64Ctor := m.GetGlobal("Float64Array")
	bi64Ctor := m.GetGlobal("BigInt64Array")

	negZero := math.Copysign(0, -1)
	fArr := invokeMethod(t, m, f64Ctor, "of", vm.NumVal(math.NaN()), vm.NumVal(3), vm.NumVal(0), vm.NumVal(negZero), vm.NumVal(-2))

	// indexOf / lastIndexOf never match NaN; includes matches NaN via SameValueZero.
	if got := invokeMethod(t, m, fArr, "indexOf", vm.NumVal(math.NaN())).Num; got != -1 {
		t.Fatalf("indexOf(NaN) = %v, want -1", got)
	}
	if got := invokeMethod(t, m, fArr, "lastIndexOf", vm.NumVal(math.NaN())).Num; got != -1 {
		t.Fatalf("lastIndexOf(NaN) = %v, want -1", got)
	}
	if !invokeMethod(t, m, fArr, "includes", vm.NumVal(math.NaN())).Bool {
		t.Fatalf("includes(NaN) = false, want true")
	}

	// Negative fromIndex for indexOf, lastIndexOf, and includes.
	if got := invokeMethod(t, m, fArr, "indexOf", vm.NumVal(0), vm.NumVal(-2)).Num; got != 3 {
		t.Fatalf("indexOf(0, -2) = %v, want 3", got)
	}
	if got := invokeMethod(t, m, fArr, "lastIndexOf", vm.NumVal(0), vm.NumVal(-3)).Num; got != 2 {
		t.Fatalf("lastIndexOf(0, -3) = %v, want 2", got)
	}
	if !invokeMethod(t, m, fArr, "includes", vm.NumVal(-2), vm.NumVal(-1)).Bool {
		t.Fatalf("includes(-2, -1) = false, want true")
	}

	// Default numeric sort orders -2, -0, +0, 3, NaN.
	sorted := invokeMethod(t, m, fArr, "toSorted")
	sb, _ := AsTyped(m, sorted)
	nums := sb.Nums(m)
	if nums[0] != -2 || nums[1] != 0 || !math.Signbit(nums[1]) || nums[2] != 0 || math.Signbit(nums[2]) || nums[3] != 3 || !math.IsNaN(nums[4]) {
		t.Fatalf("toSorted Float64Array = %v", nums)
	}

	// BigInt64Array search and sort.
	bArr := invokeMethod(t, m, bi64Ctor, "of", vm.BigVal(vm.BigSmall(30)), vm.BigVal(vm.BigSmall(-5)), vm.BigVal(vm.BigSmall(10)))
	if got := invokeMethod(t, m, bArr, "indexOf", vm.BigVal(vm.BigSmall(-5))).Num; got != 1 {
		t.Fatalf("BigInt64Array.indexOf(-5) = %v, want 1", got)
	}
	if got := invokeMethod(t, m, bArr, "lastIndexOf", vm.BigVal(vm.BigSmall(10))).Num; got != 2 {
		t.Fatalf("BigInt64Array.lastIndexOf(10) = %v, want 2", got)
	}
	if !invokeMethod(t, m, bArr, "includes", vm.BigVal(vm.BigSmall(30))).Bool {
		t.Fatalf("BigInt64Array.includes(30) = false, want true")
	}
	invokeMethod(t, m, bArr, "sort")
	if got := m.Text(invokeMethod(t, m, bArr, "toString").Str); got != "-5,10,30" {
		t.Fatalf("BigInt64Array.sort = %q, want -5,10,30", got)
	}

	// Custom comparator descending sort and non-callable comparator error.
	desc := m.NativeFunction("desc", 2, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.NumVal(args[1].Num - args[0].Num), nil
	}, vm.Undef())
	u8 := invokeMethod(t, m, m.GetGlobal("Uint8Array"), "of", vm.NumVal(2), vm.NumVal(5), vm.NumVal(1), vm.NumVal(4))
	invokeMethod(t, m, u8, "sort", desc)
	if got := m.Text(invokeMethod(t, m, u8, "toString").Str); got != "5,4,2,1" {
		t.Fatalf("custom sort = %q, want 5,4,2,1", got)
	}
	invokeMethodErr(t, m, u8, "sort", vm.NumVal(42))
}

func TestTypedArrayHugeFiniteIndices(t *testing.T) {
	// Verify that a finite index beyond the int range clamps like an infinite
	// one; converting it to int first gives a platform dependent result.
	m := vm.NewDefault()
	Setup(m)
	arr := invokeMethod(t, m, m.GetGlobal("Uint8Array"), "of", vm.NumVal(3), vm.NumVal(1), vm.NumVal(2), vm.NumVal(1))
	huge, negHuge := vm.NumVal(1e20), vm.NumVal(-1e20)

	// Relative ranges clamp to the length or to zero.
	if got := m.Text(invokeMethod(t, m, invokeMethod(t, m, arr, "slice", vm.NumVal(0), huge), "join").Str); got != "3,1,2,1" {
		t.Fatalf("slice(0, 1e20) = %q, want 3,1,2,1", got)
	}
	if got := m.Text(invokeMethod(t, m, invokeMethod(t, m, arr, "subarray", negHuge), "join").Str); got != "3,1,2,1" {
		t.Fatalf("subarray(-1e20) = %q, want 3,1,2,1", got)
	}

	// Single indices out of range read undefined or throw.
	if v := invokeMethod(t, m, arr, "at", huge); v.Kind != vm.KindUndef {
		t.Fatalf("at(1e20) = %v, want undefined", v)
	}
	if v := invokeMethod(t, m, arr, "at", negHuge); v.Kind != vm.KindUndef {
		t.Fatalf("at(-1e20) = %v, want undefined", v)
	}
	invokeMethodErr(t, m, arr, "with", huge, vm.NumVal(0))
	invokeMethodErr(t, m, arr, "with", negHuge, vm.NumVal(0))

	// lastIndexOf searches everything from a huge start and nothing from a huge
	// negative one.
	if got := invokeMethod(t, m, arr, "lastIndexOf", vm.NumVal(1), huge).Num; got != 3 {
		t.Fatalf("lastIndexOf(1, 1e20) = %v, want 3", got)
	}
	if got := invokeMethod(t, m, arr, "lastIndexOf", vm.NumVal(1), negHuge).Num; got != -1 {
		t.Fatalf("lastIndexOf(1, -1e20) = %v, want -1", got)
	}
}
