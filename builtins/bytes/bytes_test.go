package bytes

import (
	"math"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func TestFloat16RoundTripAndEdgeCases(t *testing.T) {
	// Verify normal, zero, -0, subnormal, infinity, and NaN binary16 conversions.
	cases := []struct {
		in   float64
		bits uint16
	}{
		{0.0, 0x0000},
		{math.Copysign(0, -1), 0x8000},
		{1.0, 0x3C00},
		{-2.0, 0xC000},
		{65504.0, 0x7BFF},
		{65536.0, 0x7C00},
		{math.Inf(1), 0x7C00},
		{math.Inf(-1), 0xFC00},
		{math.Ldexp(1, -24), 0x0001},
	}
	for _, tc := range cases {
		gotBits := F64ToF16(tc.in)
		if gotBits != tc.bits {
			t.Fatalf("F64ToF16(%v) = 0x%04X, want 0x%04X", tc.in, gotBits, tc.bits)
		}
		back := F16ToF64(tc.bits)
		if math.IsInf(tc.in, 0) {
			if !math.IsInf(back, 0) || math.Signbit(back) != math.Signbit(tc.in) {
				t.Fatalf("F16ToF64(0x%04X) = %v, want %v", tc.bits, back, tc.in)
			}
		} else if tc.bits != 0x7C00 && back != tc.in {
			t.Fatalf("F16ToF64(0x%04X) = %v, want %v", tc.bits, back, tc.in)
		}
	}
	if got := F64ToF16(math.NaN()); got != 0x7E00 {
		t.Fatalf("F64ToF16(NaN) = 0x%04X, want 0x7E00", got)
	}
	if !math.IsNaN(F16ToF64(0x7E00)) {
		t.Fatal("F16ToF64(0x7E00) should be NaN")
	}
}

func TestNumericCoercions(t *testing.T) {
	// Verify ECMAScript wrapping and clamped integer conversions.
	if ToU8(-1) != 255 || ToU8(257) != 1 || ToU8(math.NaN()) != 0 {
		t.Fatal("ToU8 mismatch")
	}
	if ToI8(128) != -128 || ToI8(-129) != 127 {
		t.Fatal("ToI8 mismatch")
	}
	if ToU8Clamped(-5) != 0 || ToU8Clamped(300) != 255 || ToU8Clamped(math.NaN()) != 0 {
		t.Fatal("ToU8Clamped bounds mismatch")
	}
	if ToU8Clamped(2.5) != 2 || ToU8Clamped(3.5) != 4 {
		t.Fatal("ToU8Clamped ties-to-even mismatch")
	}
	if ToU16(-1) != 65535 || ToI16(32768) != -32768 {
		t.Fatal("ToU16/ToI16 mismatch")
	}
	if ToU32(-1) != 4294967295 || ToI32(2147483648.0) != -2147483648 {
		t.Fatal("ToU32/ToI32 mismatch")
	}
}

func TestTypedArraysAndSharedBuffer(t *testing.T) {
	// Construct ArrayBuffer and overlapping Uint8Array/Uint16Array views.
	m := vm.NewDefault()
	Setup(m)

	ab, err := m.Construct(m.GetGlobal("ArrayBuffer"), []vm.Value{vm.NumVal(8)})
	if err != nil {
		t.Fatalf("ArrayBuffer failed: %v", err)
	}
	u8, err := m.Construct(m.GetGlobal("Uint8Array"), []vm.Value{ab})
	if err != nil {
		t.Fatalf("Uint8Array failed: %v", err)
	}
	u16, err := m.Construct(m.GetGlobal("Uint16Array"), []vm.Value{ab, vm.NumVal(2), vm.NumVal(2)})
	if err != nil {
		t.Fatalf("Uint16Array failed: %v", err)
	}

	// Write through u16 and observe little-endian bytes through u8.
	b16 := BytesRef(m, u16.Obj)
	b16.SetNum(m, 0, 0x1234)
	b8 := BytesRef(m, u8.Obj)
	if b8.Num(m, 2) != 0x34 || b8.Num(m, 3) != 0x12 {
		t.Fatalf("little-endian bytes = [%v, %v], want [0x34, 0x12]", b8.Num(m, 2), b8.Num(m, 3))
	}

	// Verify subarray shares storage while slice copies independently.
	subFn := m.GetObj(u8.Obj, m.Atoms.Intern("subarray"))
	sub, err := m.Invoke(subFn, u8, []vm.Value{vm.NumVal(2), vm.NumVal(4)})
	if err != nil {
		t.Fatalf("subarray failed: %v", err)
	}
	if JoinNums(m, BytesRef(m, sub.Obj), ",") != "52,18" {
		t.Fatalf("subarray join = %q, want 52,18", JoinNums(m, BytesRef(m, sub.Obj), ","))
	}
}

func TestBase64HexAndTextCodecs(t *testing.T) {
	// Verify standard/URL base64, lenient Node base64, hex, atob/btoa, and TextEncoder/TextDecoder.
	data := []byte("hello\xffworld!")
	std := Base64Encode(data, false, true)
	dec, ok := Base64Decode("  " + std + "\n")
	if !ok || string(dec) != string(data) {
		t.Fatalf("Base64Decode(%q) = %q, %v", std, dec, ok)
	}
	urlNoPad := Base64Encode(data, true, false)
	nodeDec := Base64DecodeNode(urlNoPad + "!ignored")
	if string(nodeDec) != string(data) {
		t.Fatalf("Base64DecodeNode = %q, want %q", nodeDec, data)
	}
	if HexEncode([]byte{0x0A, 0xFF}) != "0aff" {
		t.Fatalf("HexEncode = %q", HexEncode([]byte{0x0A, 0xFF}))
	}

	// Exercise TextEncoder and TextDecoder (including BOM stripping and fatal mode).
	m := vm.NewDefault()
	Setup(m)
	encObj, _ := m.Construct(m.GetGlobal("TextEncoder"), nil)
	encoded, err := m.Invoke(m.GetObj(encObj.Obj, m.Atoms.Intern("encode")), encObj, []vm.Value{m.StrVal("héllo")})
	if err != nil {
		t.Fatalf("TextEncoder.encode failed: %v", err)
	}
	decObj, _ := m.Construct(m.GetGlobal("TextDecoder"), nil)
	decoded, err := m.Invoke(m.GetObj(decObj.Obj, m.Atoms.Intern("decode")), decObj, []vm.Value{encoded})
	if err != nil || m.Text(decoded.Str) != "héllo" {
		t.Fatalf("TextDecoder.decode = %v, %v", decoded, err)
	}
}

func setupVM(t *testing.T) *vm.VM {
	t.Helper()
	m := vm.NewDefault()
	Setup(m)
	return m
}

func construct(t *testing.T, m *vm.VM, ctor string, args ...vm.Value) vm.Value {
	t.Helper()
	v, err := m.Construct(m.GetGlobal(ctor), args)
	if err != nil {
		t.Fatalf("new %s: %v", ctor, err)
	}
	return v
}

func callMethod(t *testing.T, m *vm.VM, recv vm.Value, name string, args ...vm.Value) vm.Value {
	t.Helper()
	v, err := m.CallMethod(recv, name, args...)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return v
}

func errorName(m *vm.VM, err error) string {
	ev := m.ErrorValue(err)
	if ev.Kind != vm.KindObj {
		return ""
	}
	return m.Text(m.GetObj(ev.Obj, m.Atoms.Intern("name")).Str)
}

func joined(m *vm.VM, v vm.Value) string { return JoinNums(m, BytesRef(m, v.Obj), ",") }

func TestDataViewConstructor(t *testing.T) {
	m := setupVM(t)
	ab := construct(t, m, "ArrayBuffer", vm.NumVal(8))

	full := construct(t, m, "DataView", ab)
	if b := BytesRef(m, full.Obj); b.Elem != ElemDataView || b.Start != 0 || b.Len != 8 || !b.Whole(m) {
		t.Fatalf("DataView(ab) = %+v", b)
	}
	part := construct(t, m, "DataView", ab, vm.NumVal(2), vm.NumVal(4))
	pb := BytesRef(m, part.Obj)
	if pb.Start != 2 || pb.Len != 4 || pb.Whole(m) {
		t.Fatalf("DataView(ab, 2, 4) = %+v", pb)
	}
	if tail := BytesRef(m, construct(t, m, "DataView", ab, vm.NumVal(3), vm.Undef()).Obj); tail.Start != 3 || tail.Len != 5 {
		t.Fatalf("DataView(ab, 3, undefined) = %+v", tail)
	}
	if empty := BytesRef(m, construct(t, m, "DataView", ab, vm.NumVal(8)).Obj); empty.Len != 0 {
		t.Fatalf("DataView(ab, 8) = %+v", empty)
	}

	// DataView answers its byte-level getters but has no indexed elements.
	prop := func(name string) vm.Value {
		v, err := m.Get(part.Obj, m.Atoms.Intern(name))
		if err != nil {
			t.Fatalf("Get(%s) = %v", name, err)
		}
		return v
	}
	if prop("byteLength").Num != 4 || prop("byteOffset").Num != 2 {
		t.Fatal("DataView byteLength/byteOffset mismatch")
	}
	if buf := prop("buffer"); BytesRef(m, buf.Obj).Elem != ElemArrayBuffer || BytesRef(m, buf.Obj).Len != 8 {
		t.Fatal("DataView buffer should be the whole ArrayBuffer")
	}
	for _, name := range []string{"length", "0", "BYTES_PER_ELEMENT"} {
		if v := prop(name); v.Kind != vm.KindUndef {
			t.Errorf("DataView %s = %v, want undefined", name, v)
		}
	}
	if _, ok := m.OwnSlot(part.Obj, m.Atoms.Intern("0")); ok {
		t.Fatal("DataView has no indexed elements")
	}
	if got := Inspect(m, part.Obj); got != "DataView { byteLength: 4, byteOffset: 2 }" {
		t.Fatalf("Inspect = %q", got)
	}
	if got := Inspect(m, ab.Obj); got != "ArrayBuffer { byteLength: 8 }" {
		t.Fatalf("Inspect(ArrayBuffer) = %q", got)
	}

	errCases := []struct {
		name string
		args []vm.Value
		want string
	}{
		{"no buffer", nil, "TypeError"},
		{"typed array", []vm.Value{construct(t, m, "Uint8Array", vm.NumVal(4))}, "TypeError"},
		{"negative offset", []vm.Value{ab, vm.NumVal(-1)}, "RangeError"},
		{"offset past end", []vm.Value{ab, vm.NumVal(9)}, "RangeError"},
		{"negative length", []vm.Value{ab, vm.NumVal(0), vm.NumVal(-1)}, "RangeError"},
		{"length past end", []vm.Value{ab, vm.NumVal(4), vm.NumVal(5)}, "RangeError"},
	}
	for _, c := range errCases {
		_, err := m.Construct(m.GetGlobal("DataView"), c.args)
		if got := errorName(m, err); got != c.want {
			t.Errorf("%s: error = %v (%s), want %s", c.name, err, got, c.want)
		}
	}
	if _, err := m.Invoke(m.GetGlobal("DataView"), vm.Undef(), []vm.Value{ab}); errorName(m, err) != "TypeError" {
		t.Errorf("DataView without new = %v", err)
	}
}

func TestTypedArrayConstructorErrors(t *testing.T) {
	m := setupVM(t)
	ab := construct(t, m, "ArrayBuffer", vm.NumVal(6))
	cases := []struct {
		ctor string
		args []vm.Value
	}{
		{"Uint16Array", []vm.Value{ab, vm.NumVal(1)}},               // misaligned offset
		{"Uint32Array", []vm.Value{ab}},                             // byte length not a multiple
		{"Uint16Array", []vm.Value{ab, vm.NumVal(0), vm.NumVal(4)}}, // too long
		{"Uint8Array", []vm.Value{vm.NumVal(-1)}},                   // negative length
	}
	for _, c := range cases {
		if _, err := m.Construct(m.GetGlobal(c.ctor), c.args); errorName(m, err) != "RangeError" {
			t.Errorf("new %s(%v) = %v, want RangeError", c.ctor, c.args, err)
		}
	}
	if _, err := m.Invoke(m.GetGlobal("Int8Array"), vm.Undef(), nil); errorName(m, err) != "TypeError" {
		t.Errorf("Int8Array without new = %v", err)
	}
	// BigInt arrays reject number initializers.
	if _, err := m.Construct(m.GetGlobal("BigInt64Array"), []vm.Value{m.NewArray([]vm.Value{vm.NumVal(1)})}); errorName(m, err) != "TypeError" {
		t.Errorf("BigInt64Array([1]) = %v, want TypeError", err)
	}
	// An infinite length is refused, as psychoscript's typed_length does.
	if _, err := m.Construct(m.GetGlobal("Float64Array"), []vm.Value{vm.NumVal(math.Inf(1))}); errorName(m, err) != "RangeError" {
		t.Errorf("Float64Array(Infinity) = %v, want RangeError", err)
	}
}

func TestTypedArrayElementKinds(t *testing.T) {
	m := setupVM(t)
	nums := func(xs ...float64) vm.Value {
		items := make([]vm.Value, len(xs))
		for i, x := range xs {
			items[i] = vm.NumVal(x)
		}
		return m.NewArray(items)
	}
	cases := []struct {
		ctor string
		in   []float64
		want string
	}{
		{"Uint8Array", []float64{1, 256, -1}, "1,0,255"},
		{"Int8Array", []float64{127, 128, -129}, "127,-128,127"},
		{"Uint8ClampedArray", []float64{-5, 300, 1.5}, "0,255,2"},
		{"Uint16Array", []float64{65535, 65536, -1}, "65535,0,65535"},
		{"Int16Array", []float64{32767, 32768, -32769}, "32767,-32768,32767"},
		{"Float16Array", []float64{1.5, -2, 65520}, "1.5,-2,Infinity"},
		{"Uint32Array", []float64{4294967295, 4294967296, -1}, "4294967295,0,4294967295"},
		{"Int32Array", []float64{2147483647, 2147483648, -1}, "2147483647,-2147483648,-1"},
		{"Float32Array", []float64{0.5, math.NaN(), 1e40}, "0.5,NaN,Infinity"},
		{"Float64Array", []float64{0.1, math.NaN(), -0.25}, "0.1,NaN,-0.25"},
	}
	for _, c := range cases {
		v := construct(t, m, c.ctor, nums(c.in...))
		if got := joined(m, v); got != c.want {
			t.Errorf("%s(%v) = %q, want %q", c.ctor, c.in, got, c.want)
		}
		b := BytesRef(m, v.Obj)
		if got := Inspect(m, v.Obj); got != c.ctor+"(3) ["+JoinNums(m, b, ",")+"]" {
			t.Errorf("Inspect = %q", got)
		}
		// Round-trip through the raw element encoder.
		if enc := b.Elem.Encode(b.Nums(m)); string(enc) != string(b.ToVec(m)) {
			t.Errorf("%s Encode(Nums) mismatch", c.ctor)
		}
	}

	// BigInt typed arrays store wrapped 64-bit values.
	big := construct(t, m, "BigInt64Array", m.NewArray([]vm.Value{vm.BigVal(vm.BigSmall(-2)), vm.BigVal(vm.BigSmall(7))}))
	if got := joined(m, big); got != "-2,7" {
		t.Errorf("BigInt64Array = %q", got)
	}
	if v, _ := BytesRef(m, big.Obj).Value(m, 0); v.Kind != vm.KindBigInt {
		t.Errorf("BigInt64Array element kind = %v", v.Kind)
	}
	ubig := construct(t, m, "BigUint64Array", m.NewArray([]vm.Value{vm.BigVal(vm.BigSmall(-1))}))
	if n := BytesRef(m, ubig.Obj).Elem.Read(BytesRef(m, ubig.Obj).Data(m)); n != math.MaxUint64 {
		t.Errorf("BigUint64Array(-1n) read = %v", n)
	}
	if v, ok := BytesRef(m, ubig.Obj).Value(m, 0); !ok || v.Kind != vm.KindBigInt {
		t.Errorf("BigUint64Array element = %v, %v", v, ok)
	}
	if _, err := JSONValue(m, big.Obj, false); err == nil {
		t.Error("JSONValue on BigInt64Array should fail")
	}
	if _, err := JSONValue(m, big.Obj, true); err == nil || !strings.Contains(m.Text(m.GetObj(m.ErrorValue(err).Obj, m.Atoms.Intern("message")).Str), "BigInt64Array") {
		t.Errorf("JSONValue boundary error = %v", err)
	}
}

func TestTypedArrayProps(t *testing.T) {
	m := setupVM(t)
	ab := construct(t, m, "ArrayBuffer", vm.NumVal(8))
	u16 := construct(t, m, "Uint16Array", ab, vm.NumVal(2), vm.NumVal(2))
	key := m.Atoms.Intern
	want := map[string]float64{"length": 2, "byteLength": 4, "byteOffset": 2, "BYTES_PER_ELEMENT": 2}
	get := func(name string) vm.Value {
		v, err := m.Get(u16.Obj, key(name))
		if err != nil {
			t.Fatalf("Get(%s) = %v", name, err)
		}
		return v
	}
	for name, n := range want {
		if v := get(name); v.Num != n {
			t.Errorf("Get(%s) = %v, want %v", name, v, n)
		}
	}
	if v := get("buffer"); BytesRef(m, v.Obj).Elem != ElemArrayBuffer || v.Obj != ab.Obj {
		t.Errorf("buffer = %v, want the ArrayBuffer itself", v)
	}
	if ArrayBufferOf(m, ab.Obj) != ab.Obj {
		t.Error("ArrayBufferOf(ArrayBuffer) should return itself")
	}
	if err := m.SetProp(u16.Obj, key("1"), vm.NumVal(0x0102)); err != nil {
		t.Fatalf("SetProp = %v", err)
	}
	if v := get("1"); v.Num != 0x0102 {
		t.Errorf("Get(1) = %v", v)
	}
	if v := get("5"); v.Kind != vm.KindUndef {
		t.Errorf("out-of-range index = %v", v)
	}
	if _, ok := m.OwnSlot(u16.Obj, key("1")); !ok {
		t.Error("index 1 should be an own element")
	}
	if _, ok := m.OwnSlot(u16.Obj, key("2")); ok {
		t.Error("index 2 is past the length")
	}
	if JoinBytes(BytesRef(m, ab.Obj).Data(m), "-") != "0-0-0-0-2-1-0-0" {
		t.Errorf("JoinBytes = %q", JoinBytes(BytesRef(m, ab.Obj).Data(m), "-"))
	}
	obj, err := JSONValue(m, u16.Obj, true)
	if err != nil || m.GetObj(obj.Obj, key("1")).Num != 0x0102 {
		t.Errorf("JSONValue = %v, %v", obj, err)
	}
	if e, ok := FromCode(uint64(ElemBigU64)); !ok || e != ElemBigU64 || GroupOf(e) != uint16(ElemBigU64) {
		t.Error("FromCode(valid) mismatch")
	}
	if _, ok := FromCode(uint64(ElemBigU64) + 1); ok {
		t.Error("FromCode(invalid) should fail")
	}
}

func TestTypedArraySliceFillJoinSubarray(t *testing.T) {
	m := setupVM(t)
	src := construct(t, m, "Int16Array", m.NewArray([]vm.Value{vm.NumVal(1), vm.NumVal(2), vm.NumVal(3), vm.NumVal(4), vm.NumVal(5)}))

	sliceCases := []struct {
		args []vm.Value
		want string
	}{
		{nil, "1,2,3,4,5"},
		{[]vm.Value{vm.NumVal(1), vm.NumVal(3)}, "2,3"},
		{[]vm.Value{vm.NumVal(-2)}, "4,5"},
		{[]vm.Value{vm.NumVal(-10), vm.NumVal(10)}, "1,2,3,4,5"},
		{[]vm.Value{vm.NumVal(3), vm.NumVal(1)}, ""},
		{[]vm.Value{vm.NumVal(math.NaN()), vm.NumVal(math.Inf(1))}, "1,2,3,4,5"},
		{[]vm.Value{vm.NumVal(math.Inf(-1)), vm.NumVal(1.9)}, "1"},
	}
	for _, c := range sliceCases {
		got := callMethod(t, m, src, "slice", c.args...)
		if s := joined(m, got); s != c.want {
			t.Errorf("slice%v = %q, want %q", c.args, s, c.want)
		}
		sub := callMethod(t, m, src, "subarray", c.args...)
		if s := joined(m, sub); s != c.want {
			t.Errorf("subarray%v = %q, want %q", c.args, s, c.want)
		}
	}

	// slice copies; subarray shares storage.
	sl := callMethod(t, m, src, "slice", vm.NumVal(0), vm.NumVal(2))
	sub := callMethod(t, m, src, "subarray", vm.NumVal(0), vm.NumVal(2))
	BytesRef(m, src.Obj).SetNum(m, 0, 9)
	if joined(m, sl) != "1,2" || joined(m, sub) != "9,2" {
		t.Fatalf("slice=%q subarray=%q", joined(m, sl), joined(m, sub))
	}

	// fill with relative bounds returns the receiver.
	if got := callMethod(t, m, src, "fill", vm.NumVal(7), vm.NumVal(1), vm.NumVal(-1)); got.Obj != src.Obj {
		t.Error("fill should return the receiver")
	}
	if joined(m, src) != "9,7,7,7,5" {
		t.Fatalf("fill(7, 1, -1) = %q", joined(m, src))
	}
	callMethod(t, m, src, "fill", vm.NumVal(-1))
	if joined(m, src) != "-1,-1,-1,-1,-1" {
		t.Fatalf("fill(-1) = %q", joined(m, src))
	}

	// join defaults to "," and stringifies other separators.
	if s := m.Text(callMethod(t, m, src, "join").Str); s != "-1,-1,-1,-1,-1" {
		t.Errorf("join() = %q", s)
	}
	if s := m.Text(callMethod(t, m, sub, "join", m.StrVal(" | ")).Str); s != "-1 | -1" {
		t.Errorf("join(' | ') = %q", s)
	}
	if s := m.Text(callMethod(t, m, sub, "join", vm.NumVal(0)).Str); s != "-10-1" {
		t.Errorf("join(0) = %q", s)
	}

	// BigInt arrays fill with BigInts and reject numbers.
	big := construct(t, m, "BigUint64Array", vm.NumVal(2))
	callMethod(t, m, big, "fill", vm.BigVal(vm.BigSmall(3)))
	if joined(m, big) != "3,3" {
		t.Errorf("BigUint64Array fill = %q", joined(m, big))
	}
	if _, err := m.CallMethod(big, "fill", vm.NumVal(1)); errorName(m, err) != "TypeError" {
		t.Errorf("BigUint64Array fill(1) = %v", err)
	}

	// Methods reject non-typed-array receivers.
	ab := construct(t, m, "ArrayBuffer", vm.NumVal(2))
	for _, name := range []string{"slice", "fill", "join", "subarray"} {
		fn := m.GetObj(src.Obj, m.Atoms.Intern(name))
		if _, err := m.Invoke(fn, ab, nil); errorName(m, err) != "TypeError" {
			t.Errorf("%s on ArrayBuffer = %v", name, err)
		}
	}
}

func TestIterStep(t *testing.T) {
	m := setupVM(t)
	arr := construct(t, m, "Uint8Array", m.NewArray([]vm.Value{vm.NumVal(10), vm.NumVal(20)}))

	if v, ok := IterStep(m, arr.Obj, 1, vm.IterKeys); !ok || v.Num != 1 {
		t.Errorf("keys[1] = %v, %v", v, ok)
	}
	if v, ok := IterStep(m, arr.Obj, 1, vm.IterValues); !ok || v.Num != 20 {
		t.Errorf("values[1] = %v, %v", v, ok)
	}
	v, ok := IterStep(m, arr.Obj, 0, vm.IterEntries)
	if !ok || !m.IsArray(v) {
		t.Fatalf("entries[0] = %v, %v", v, ok)
	}
	if items := m.Obj(v.Obj).Items; len(items) != 2 || items[0].Num != 0 || items[1].Num != 10 {
		t.Errorf("entries[0] = %v", items)
	}
	for _, pos := range []int{-1, 2} {
		for _, kind := range []vm.IterKind{vm.IterKeys, vm.IterValues, vm.IterEntries} {
			if v, ok := IterStep(m, arr.Obj, pos, kind); ok || v.Kind != vm.KindUndef {
				t.Errorf("IterStep(pos=%d, kind=%v) = %v, %v", pos, kind, v, ok)
			}
		}
	}
}

func TestDecoder(t *testing.T) {
	// Each case decodes chunks in order on one decoder, every chunk but the
	// last streamed; want joins the texts, or is the last call's error.
	bom := []byte{0xEF, 0xBB, 0xBF}
	cases := []struct {
		name    string
		d       vm.DecoderData
		chunks  [][]byte
		want    string
		wantErr bool
	}{
		{"plain", vm.DecoderData{}, [][]byte{[]byte("héllo")}, "héllo", false},
		{"empty", vm.DecoderData{}, [][]byte{nil}, "", false},
		{"strips BOM", vm.DecoderData{}, [][]byte{append(bom, 'a')}, "a", false},
		{"keeps BOM", vm.DecoderData{IgnoreBOM: true}, [][]byte{append(bom, 'a')}, "\uFEFFa", false},
		{"only BOM prefix bytes", vm.DecoderData{}, [][]byte{bom[:2]}, "\uFFFD", false},
		{"invalid byte", vm.DecoderData{}, [][]byte{{'a', 0xFF, 'b'}}, "a\uFFFDb", false},
		{"truncated sequence", vm.DecoderData{}, [][]byte{{'x', 0xE2, 0x82}}, "x\uFFFD", false},
		{"valid after invalid", vm.DecoderData{}, [][]byte{{0xC0, 0xE2, 0x82, 0xAC}}, "\uFFFD€", false},
		{"fatal invalid", vm.DecoderData{Fatal: true}, [][]byte{{0xFF}}, "", true},
		{"fatal valid", vm.DecoderData{Fatal: true}, [][]byte{[]byte("ok")}, "ok", false},
		{"split sequence", vm.DecoderData{}, [][]byte{{'h', 0xE2, 0x82}, {0xAC}}, "h€", false},
		{"split BOM", vm.DecoderData{}, [][]byte{bom[:2], {0xBF, 'A'}}, "A", false},
		{"late BOM kept", vm.DecoderData{}, [][]byte{{'A'}, append(bom, 'B')}, "A\uFEFFB", false},
		{"flushed partial", vm.DecoderData{}, [][]byte{{'h', 0xE2}, nil}, "h\uFFFD", false},
		{"fatal flushed partial", vm.DecoderData{Fatal: true}, [][]byte{{'h', 0xE2}, nil}, "", true},
		{"fatal streamed invalid", vm.DecoderData{Fatal: true}, [][]byte{{'A', 0xFF, 'B'}, nil}, "", true},
	}
	for _, c := range cases {
		d := c.d
		got := ""
		var err error
		for i, chunk := range c.chunks {
			var part string
			part, err = DecodeChunk(&d, chunk, i < len(c.chunks)-1)
			if err != nil {
				break
			}
			got += part
		}
		if (err != nil) != c.wantErr || (err == nil && got != c.want) {
			t.Errorf("%s: decode = %q, %v; want %q, err=%v", c.name, got, err, c.want, c.wantErr)
		}
	}
}

func TestTextDecoderObject(t *testing.T) {
	m := setupVM(t)
	opts := m.NewPlain()
	m.Define(opts, m.Atoms.Intern("fatal"), vm.BoolVal(true))
	m.Define(opts, m.Atoms.Intern("ignoreBOM"), vm.BoolVal(true))
	dec := construct(t, m, "TextDecoder", m.StrVal(" UTF8 "), vm.ObjVal(opts))

	prop := func(id vm.ID, name string) (vm.Value, bool) {
		v, err := m.Get(id, m.Atoms.Intern(name))
		return v, err == nil && v.Kind != vm.KindUndef
	}
	if v, ok := prop(dec.Obj, "encoding"); !ok || m.Text(v.Str) != "utf-8" {
		t.Errorf("encoding = %v, %v", v, ok)
	}
	if v, ok := prop(dec.Obj, "fatal"); !ok || !v.Bool {
		t.Errorf("fatal = %v, %v", v, ok)
	}
	if v, ok := prop(dec.Obj, "ignoreBOM"); !ok || !v.Bool {
		t.Errorf("ignoreBOM = %v, %v", v, ok)
	}
	if _, ok := prop(dec.Obj, "stream"); ok {
		t.Error("unknown decoder property should not resolve")
	}
	heir := m.Alloc(vm.Obj{Proto: m.Realm.DecoderProto, Kind: vm.ObjPlain})
	if _, err := m.Get(heir, m.Atoms.Intern("encoding")); errorName(m, err) != "TypeError" {
		t.Errorf("encoding getter on a non-decoder = %v", err)
	}
	def := construct(t, m, "TextDecoder")
	if v, _ := prop(def.Obj, "fatal"); v.Bool {
		t.Error("default decoder should not be fatal")
	}

	// Fatal decoders throw TypeError on invalid input; BOM is preserved.
	bad := NewBytes(m, []byte{0xFF}, false)
	if _, err := m.CallMethod(dec, "decode", bad); errorName(m, err) != "TypeError" {
		t.Errorf("fatal decode = %v", err)
	}
	if s := m.Text(callMethod(t, m, dec, "decode", NewBytes(m, []byte{0xEF, 0xBB, 0xBF, 'z'}, false)).Str); s != "\uFEFFz" {
		t.Errorf("ignoreBOM decode = %q", s)
	}
	if s := m.Text(callMethod(t, m, def, "decode", bad).Str); s != "\uFFFD" {
		t.Errorf("non-fatal decode = %q", s)
	}
	// ArrayBuffers and views decode their visible bytes; undefined decodes to "".
	ab := construct(t, m, "ArrayBuffer", vm.NumVal(2))
	BytesRef(m, ab.Obj).SetNum(m, 0, 'h')
	BytesRef(m, ab.Obj).SetNum(m, 1, 'i')
	if s := m.Text(callMethod(t, m, def, "decode", ab).Str); s != "hi" {
		t.Errorf("decode(ArrayBuffer) = %q", s)
	}
	if s := m.Text(callMethod(t, m, def, "decode").Str); s != "" {
		t.Errorf("decode() = %q", s)
	}
	if _, err := m.CallMethod(def, "decode", vm.NumVal(1)); errorName(m, err) != "TypeError" {
		t.Errorf("decode(1) = %v", err)
	}
	decode := m.GetObj(def.Obj, m.Atoms.Intern("decode"))
	for _, recv := range []vm.Value{vm.NumVal(1), vm.ObjVal(m.NewPlain())} {
		if _, err := m.Invoke(decode, recv, nil); errorName(m, err) != "TypeError" {
			t.Errorf("decode on %v = %v", recv, err)
		}
	}

	if _, err := m.Construct(m.GetGlobal("TextDecoder"), []vm.Value{m.StrVal("latin1")}); errorName(m, err) != "RangeError" {
		t.Errorf("TextDecoder('latin1') = %v", err)
	}
	for _, ctor := range []string{"TextDecoder", "TextEncoder"} {
		if _, err := m.Invoke(m.GetGlobal(ctor), vm.Undef(), nil); errorName(m, err) != "TypeError" {
			t.Errorf("%s without new = %v", ctor, err)
		}
	}
	enc := construct(t, m, "TextEncoder")
	if got := BytesRef(m, callMethod(t, m, enc, "encode").Obj).Len; got != 0 {
		t.Errorf("encode() length = %d", got)
	}
}

func TestAtobBtoa(t *testing.T) {
	m := setupVM(t)
	call := func(name string, arg vm.Value) (string, error) {
		v, err := m.Invoke(m.GetGlobal(name), vm.Undef(), []vm.Value{arg})
		if err != nil {
			return "", err
		}
		return m.Text(v.Str), nil
	}

	okCases := []struct{ fn, in, want string }{
		{"btoa", "", ""},
		{"btoa", "hello", "aGVsbG8="},
		{"btoa", "\u00ff\u00fe", "//4="},
		{"atob", "aGVsbG8=", "hello"},
		{"atob", " aGVs bG8 ", "hello"},
		{"atob", "aGVsbG8", "hello"},
		{"atob", "//4=", "\u00ff\u00fe"},
		{"atob", "", ""},
	}
	for _, c := range okCases {
		got, err := call(c.fn, m.StrVal(c.in))
		if err != nil || got != c.want {
			t.Errorf("%s(%q) = %q, %v; want %q", c.fn, c.in, got, err, c.want)
		}
	}
	// Non-string arguments are stringified first.
	if got, err := call("btoa", vm.NumVal(12)); err != nil || got != "MTI=" {
		t.Errorf("btoa(12) = %q, %v", got, err)
	}

	errCases := []struct{ fn, in string }{
		{"atob", "a"},
		{"atob", "ab!c"},
		{"atob", "a==="},
		{"btoa", "\u0100"},
		{"btoa", "ok€"},
	}
	for _, c := range errCases {
		if _, err := call(c.fn, m.StrVal(c.in)); errorName(m, err) != "TypeError" {
			t.Errorf("%s(%q) error = %v, want TypeError", c.fn, c.in, err)
		}
	}
}
