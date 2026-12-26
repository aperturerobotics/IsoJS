package bytes

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func invokeMethod(t *testing.T, m *vm.VM, recv vm.Value, name string, args ...vm.Value) vm.Value {
	// Look up and invoke a named method on recv, failing the test on error.
	t.Helper()
	fn := m.GetObj(recv.Obj(), m.Atoms.Intern(name))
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
	fn := m.GetObj(recv.Obj(), m.Atoms.Intern(name))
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
	if JoinNums(m, BytesRef(m, arr.Obj()), ",") != "10,20,44" {
		t.Fatalf("Uint8Array.of = %q", JoinNums(m, BytesRef(m, arr.Obj()), ","))
	}

	// Verify from() with array-like, typed array, string, and mapFn.
	fromTyped := invokeMethod(t, m, u8Ctor, "from", arr)
	if JoinNums(m, BytesRef(m, fromTyped.Obj()), ",") != "10,20,44" {
		t.Fatalf("Uint8Array.from(typed) = %q", JoinNums(m, BytesRef(m, fromTyped.Obj()), ","))
	}
	doubleFn := m.NativeFunction("dbl", 2, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.NumVal(args[0].Num * 2), nil
	}, vm.Undef())
	mapped := invokeMethod(t, m, u8Ctor, "from", m.NewArray([]vm.Value{vm.NumVal(1), vm.NumVal(2), vm.NumVal(3)}), doubleFn)
	if JoinNums(m, BytesRef(m, mapped.Obj()), ",") != "2,4,6" {
		t.Fatalf("Uint8Array.from(arr, mapFn) = %q", JoinNums(m, BytesRef(m, mapped.Obj()), ","))
	}

	like := m.NewPlain()
	m.Define(like, m.Atoms.Intern("length"), vm.NumVal(2))
	m.Define(like, m.Atoms.Intern("0"), vm.NumVal(7))
	m.Define(like, m.Atoms.Intern("1"), vm.NumVal(8))
	fromLike := invokeMethod(t, m, u8Ctor, "from", vm.ObjVal(like))
	if JoinNums(m, BytesRef(m, fromLike.Obj()), ",") != "7,8" {
		t.Fatalf("Uint8Array.from(arrayLike) = %q", JoinNums(m, BytesRef(m, fromLike.Obj()), ","))
	}

	fromStr := invokeMethod(t, m, u8Ctor, "from", m.StrVal("123"))
	if JoinNums(m, BytesRef(m, fromStr.Obj()), ",") != "1,2,3" {
		t.Fatalf("Uint8Array.from(string) = %q", JoinNums(m, BytesRef(m, fromStr.Obj()), ","))
	}
	invokeMethodErr(t, m, u8Ctor, "from", vm.NullVal())
	invokeMethodErr(t, m, u8Ctor, "from", arr, vm.NumVal(123))
}

func TestTypedArrayIterationAndHigherOrderMethods(t *testing.T) {
	// Verify keys, values, entries, map, filter, forEach, some, every, find*, reduce*.
	m := vm.NewDefault()
	Setup(m)
	u8Ctor := m.GetGlobal("Uint8Array")
	arr := invokeMethod(t, m, u8Ctor, "of", vm.NumVal(1), vm.NumVal(2), vm.NumVal(3), vm.NumVal(4))

	// Drain the values() iterator, the VM's live iterator over the view.
	it := invokeMethod(t, m, arr, "values")
	var vals []float64
	for {
		v, ok := m.StepExoticIter(it.Obj())
		if !ok {
			break
		}
		vals = append(vals, v.Num)
	}
	if len(vals) != 4 || vals[0] != 1 || vals[3] != 4 {
		t.Fatalf("values iterator yielded %v", vals)
	}

	// Verify map, filter, forEach, some, every.
	inc := m.NativeFunction("inc", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.NumVal(args[0].Num + 10), nil
	}, vm.Undef())
	mapped := invokeMethod(t, m, arr, "map", inc)
	if m.Text(invokeMethod(t, m, mapped, "toString").Str()) != "11,12,13,14" {
		t.Fatalf("map = %q", m.Text(invokeMethod(t, m, mapped, "toString").Str()))
	}

	isEven := m.NativeFunction("even", 1, func(_ *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.BoolVal(int(args[0].Num)%2 == 0), nil
	}, vm.Undef())
	filtered := invokeMethod(t, m, arr, "filter", isEven)
	if m.Text(invokeMethod(t, m, filtered, "toString").Str()) != "2,4" {
		t.Fatalf("filter = %q", m.Text(invokeMethod(t, m, filtered, "toString").Str()))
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
	if string(BytesRef(m, b64.Obj()).Data(m)) != "Hello" {
		t.Fatalf("fromBase64 = %q", string(BytesRef(m, b64.Obj()).Data(m)))
	}
	if got := m.Text(invokeMethod(t, m, b64, "toBase64").Str()); got != "SGVsbG8=" {
		t.Fatalf("toBase64 = %q", got)
	}
	opts := m.NewPlain()
	m.Define(opts, m.Atoms.Intern("alphabet"), m.StrVal("base64url"))
	m.Define(opts, m.Atoms.Intern("omitPadding"), vm.BoolVal(true))
	if got := m.Text(invokeMethod(t, m, b64, "toBase64", vm.ObjVal(opts)).Str()); got != "SGVsbG8" {
		t.Fatalf("toBase64(url, omitPadding) = %q", got)
	}

	hx := invokeMethod(t, m, u8Ctor, "fromHex", m.StrVal("deadBEEF"))
	if got := m.Text(invokeMethod(t, m, hx, "toHex").Str()); got != "deadbeef" {
		t.Fatalf("toHex = %q", got)
	}
	invokeMethodErr(t, m, u8Ctor, "fromHex", m.StrVal("abc"))
	invokeMethodErr(t, m, u8Ctor, "fromHex", m.StrVal("zzzz"))

	// Verify setFromBase64 and setFromHex with capacity limit.
	dst := NewBytes(m, make([]byte, 3), false)
	rw := invokeMethod(t, m, dst, "setFromBase64", m.StrVal("SGVsbG8="))
	if m.GetObj(rw.Obj(), m.Atoms.Intern("written")).Num != 3 {
		t.Fatalf("setFromBase64 written = %v, want 3", m.GetObj(rw.Obj(), m.Atoms.Intern("written")).Num)
	}
	if string(BytesRef(m, dst.Obj()).Data(m)) != "Hel" {
		t.Fatalf("setFromBase64 dst = %q, want Hel", string(BytesRef(m, dst.Obj()).Data(m)))
	}

	dstHex := NewBytes(m, make([]byte, 2), false)
	rwHex := invokeMethod(t, m, dstHex, "setFromHex", m.StrVal("010203"))
	if m.GetObj(rwHex.Obj(), m.Atoms.Intern("read")).Num != 4 || m.GetObj(rwHex.Obj(), m.Atoms.Intern("written")).Num != 2 {
		t.Fatalf("setFromHex unexpected rw")
	}

	// Verify TextEncoder.encodeInto counts UTF-16 units read and UTF-8 bytes written.
	te, err := m.Invoke(m.GetGlobal("TextEncoder"), vm.UninitVal(), nil)
	if err != nil {
		t.Fatalf("new TextEncoder failed: %v", err)
	}
	encDst := NewBytes(m, make([]byte, 5), false)
	encRW := invokeMethod(t, m, te, "encodeInto", m.StrVal("a🚀b"), encDst)
	if m.GetObj(encRW.Obj(), m.Atoms.Intern("read")).Num != 3 || m.GetObj(encRW.Obj(), m.Atoms.Intern("written")).Num != 5 {
		t.Fatalf("encodeInto read=%v written=%v, want 3, 5",
			m.GetObj(encRW.Obj(), m.Atoms.Intern("read")).Num,
			m.GetObj(encRW.Obj(), m.Atoms.Intern("written")).Num)
	}

	// Verify TextDecoder accepts WHATWG UTF-8 alias labels.
	td, err := m.Invoke(m.GetGlobal("TextDecoder"), vm.UninitVal(), []vm.Value{m.StrVal("unicode-1-1-utf-8")})
	if err != nil {
		t.Fatalf("new TextDecoder(unicode-1-1-utf-8) failed: %v", err)
	}
	decoded := invokeMethod(t, m, td, "decode", encDst)
	if m.Text(decoded.Str()) != "a🚀" {
		t.Fatalf("TextDecoder.decode = %q, want a🚀", m.Text(decoded.Str()))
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
	if got := m.Text(urlNoPad.Str()); got != "-__-AQ" {
		t.Fatalf("toBase64(base64url, omitPadding) = %q, want -__-AQ", got)
	}

	// Decode base64url in loose mode (no padding).
	dec := invokeMethod(t, m, u8Ctor, "fromBase64", urlNoPad, makeOpts(map[string]vm.Value{
		"alphabet":          m.StrVal("base64url"),
		"lastChunkHandling": m.StrVal("loose"),
	}))
	if got := m.Text(invokeMethod(t, m, dec, "toString").Str()); got != "251,255,254,1" {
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
	if m.GetObj(rw.Obj(), m.Atoms.Intern("read")).Num != 4 || m.GetObj(rw.Obj(), m.Atoms.Intern("written")).Num != 3 {
		t.Fatalf("stop-before-partial read=%v written=%v, want 4, 3",
			m.GetObj(rw.Obj(), m.Atoms.Intern("read")).Num,
			m.GetObj(rw.Obj(), m.Atoms.Intern("written")).Num)
	}

	// Small destination buffer stops before overflowing maxBytes.
	smallDst := invokeMethod(t, m, u8Ctor, "of", vm.NumVal(0), vm.NumVal(0))
	rwSmall := invokeMethod(t, m, smallDst, "setFromBase64", m.StrVal("AAAAAQ=="))
	if m.GetObj(rwSmall.Obj(), m.Atoms.Intern("written")).Num != 0 {
		t.Fatalf("small dst written=%v, want 0", m.GetObj(rwSmall.Obj(), m.Atoms.Intern("written")).Num)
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

func TestTypedArrayHugeFiniteIndices(t *testing.T) {
	// Verify that a finite index beyond the int range clamps like an infinite
	// one; converting it to int first gives a platform dependent result.
	m := vm.NewDefault()
	Setup(m)
	arr := invokeMethod(t, m, m.GetGlobal("Uint8Array"), "of", vm.NumVal(3), vm.NumVal(1), vm.NumVal(2), vm.NumVal(1))
	huge, negHuge := vm.NumVal(1e20), vm.NumVal(-1e20)

	// Relative ranges clamp to the length or to zero.
	if got := m.Text(invokeMethod(t, m, invokeMethod(t, m, arr, "slice", vm.NumVal(0), huge), "join").Str()); got != "3,1,2,1" {
		t.Fatalf("slice(0, 1e20) = %q, want 3,1,2,1", got)
	}
	if got := m.Text(invokeMethod(t, m, invokeMethod(t, m, arr, "subarray", negHuge), "join").Str()); got != "3,1,2,1" {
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

func TestTextDecoderDecodeSnapshotsBeforeProxyOrGetterMutation(t *testing.T) {
	// 1. Proxy get trap mutates bytes[0] from 'A' (65) to 'B' (66) during options.stream lookup.
	t.Run("proxy_trap", func(t *testing.T) {
		m := vm.NewDefault()
		Setup(m)
		u8Ctor := m.GetGlobal("Uint8Array")
		arr := invokeMethod(t, m, u8Ctor, "of", vm.NumVal(65))
		decCtor := m.GetGlobal("TextDecoder")
		dec, err := m.Construct(decCtor, nil)
		if err != nil {
			t.Fatalf("new TextDecoder: %v", err)
		}

		target := m.Alloc(vm.Obj{Proto: m.Realm.ObjectProto, Kind: vm.ObjPlain})
		handler := m.Alloc(vm.Obj{Proto: m.Realm.ObjectProto, Kind: vm.ObjPlain})
		trap := m.NativeFunction("get", 3, func(m *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
			b, ok := AsBytes(m, arr)
			if ok {
				b.Data(m)[0] = 66
			}
			return vm.BoolVal(false), nil
		}, vm.Undef())
		m.Define(handler, m.Atoms.Intern("get"), trap)
		proxyID := m.Alloc(vm.Obj{
			Proto:   m.Realm.ObjectProto,
			Kind:    vm.ObjProxy,
			Payload: &vm.ProxyData{Target: target, Handler: handler},
		})

		got := invokeMethod(t, m, dec, "decode", arr, vm.ObjVal(proxyID))
		if m.Atoms.Get(got.Str()) != "A" {
			t.Fatalf("TextDecoder.decode with mutating Proxy opts = %q, want %q", m.Atoms.Get(got.Str()), "A")
		}
		if b, _ := AsBytes(m, arr); b.Data(m)[0] != 66 {
			t.Fatalf("expected Proxy trap to have mutated bytes[0] to 66, got %d", b.Data(m)[0])
		}
	})

	// 2. Native getter on opts.stream mutates bytes[0] from 'A' (65) to 'B' (66).
	t.Run("getter_opts", func(t *testing.T) {
		m := vm.NewDefault()
		Setup(m)
		u8Ctor := m.GetGlobal("Uint8Array")
		arr := invokeMethod(t, m, u8Ctor, "of", vm.NumVal(65))
		decCtor := m.GetGlobal("TextDecoder")
		dec, err := m.Construct(decCtor, nil)
		if err != nil {
			t.Fatalf("new TextDecoder: %v", err)
		}

		optsID := m.Alloc(vm.Obj{Proto: m.Realm.ObjectProto, Kind: vm.ObjPlain})
		getter := m.NativeFunction("get stream", 0, func(m *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
			b, ok := AsBytes(m, arr)
			if ok {
				b.Data(m)[0] = 66
			}
			return vm.BoolVal(false), nil
		}, vm.Undef())
		if err := m.DefineOwnProperty(optsID, m.Atoms.Intern("stream"), vm.Descriptor{
			Get:             getter,
			HasGet:          true,
			Enumerable:      true,
			HasEnumerable:   true,
			Configurable:    true,
			HasConfigurable: true,
		}); err != nil {
			t.Fatalf("DefineOwnProperty: %v", err)
		}

		got := invokeMethod(t, m, dec, "decode", arr, vm.ObjVal(optsID))
		if m.Atoms.Get(got.Str()) != "A" {
			t.Fatalf("TextDecoder.decode with mutating getter opts = %q, want %q", m.Atoms.Get(got.Str()), "A")
		}
		if b, _ := AsBytes(m, arr); b.Data(m)[0] != 66 {
			t.Fatalf("expected getter to have mutated bytes[0] to 66, got %d", b.Data(m)[0])
		}
	})
}
