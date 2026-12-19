package bytes

import (
	"math"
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
		gotBits := vm.Float64ToFloat16(tc.in)
		if gotBits != tc.bits {
			t.Fatalf("F64ToF16(%v) = 0x%04X, want 0x%04X", tc.in, gotBits, tc.bits)
		}
		back := vm.Float16ToFloat64(tc.bits)
		if math.IsInf(tc.in, 0) {
			if !math.IsInf(back, 0) || math.Signbit(back) != math.Signbit(tc.in) {
				t.Fatalf("F16ToF64(0x%04X) = %v, want %v", tc.bits, back, tc.in)
			}
		} else if tc.bits != 0x7C00 && back != tc.in {
			t.Fatalf("F16ToF64(0x%04X) = %v, want %v", tc.bits, back, tc.in)
		}
	}
	if got := vm.Float64ToFloat16(math.NaN()); got != 0x7E00 {
		t.Fatalf("F64ToF16(NaN) = 0x%04X, want 0x7E00", got)
	}
	if !math.IsNaN(vm.Float16ToFloat64(0x7E00)) {
		t.Fatal("F16ToF64(0x7E00) should be NaN")
	}
}

func TestNumericCoercions(t *testing.T) {
	// Each integer kind wraps modulo its width; Uint8Clamped rounds halves
	// to even and clamps.
	cases := []struct {
		elem    Elem
		in, out float64
	}{
		{ElemU8, -1, 255},
		{ElemU8, 257, 1},
		{ElemU8, math.NaN(), 0},
		{ElemI8, 128, -128},
		{ElemI8, -129, 127},
		{ElemU8C, -5, 0},
		{ElemU8C, 300, 255},
		{ElemU8C, math.NaN(), 0},
		{ElemU8C, 2.5, 2},
		{ElemU8C, 3.5, 4},
		{ElemU16, -1, 65535},
		{ElemI16, 32768, -32768},
		{ElemU32, -1, 4294967295},
		{ElemI32, 2147483648, -2147483648},
		{ElemI32, 1e20, 1661992960},
		{ElemU16, math.Inf(-1), 0},
	}
	for _, c := range cases {
		var raw [8]byte
		c.elem.Write(c.in, raw[:])
		if got := c.elem.Read(raw[:]); got != c.out {
			t.Fatalf("%s: %v reads back %v, want %v", c.elem.Name(), c.in, got, c.out)
		}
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

func errorName(m *vm.VM, err error) string {
	ev := m.ErrorValue(err)
	if ev.Kind != vm.KindObj {
		return ""
	}
	return m.Text(m.GetObj(ev.Obj(), m.Atoms.Intern("name")).Str())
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

// TestTypedIterators steps a Float64Array's keys, values and entries, which
// are the VM's live iterators over the view, as psychoscript's ExoticIter.
func TestTypedIterators(t *testing.T) {
	m := setupVM(t)
	arr := construct(t, m, "Float64Array", m.NewArray([]vm.Value{vm.NumVal(1.5), vm.NumVal(2.5)}))
	step := func(name string) []vm.Value {
		it, err := m.CallMethod(arr, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if tag := m.TagOf(it); tag != "Array Iterator" {
			t.Fatalf("%s tag = %q", name, tag)
		}
		var out []vm.Value
		for {
			v, ok := m.StepExoticIter(it.Obj())
			if !ok {
				return out
			}
			out = append(out, v)
		}
	}
	if k := step("keys"); len(k) != 2 || k[1].Num != 1 {
		t.Errorf("keys = %v", k)
	}
	if v := step("values"); len(v) != 2 || v[1].Num != 2.5 {
		t.Errorf("values = %v", v)
	}
	if e := step("entries"); len(e) != 2 || !m.IsArray(e[0]) {
		t.Errorf("entries = %v", e)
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

func TestAtobBtoa(t *testing.T) {
	m := setupVM(t)
	call := func(name string, arg vm.Value) (string, error) {
		v, err := m.Invoke(m.GetGlobal(name), vm.Undef(), []vm.Value{arg})
		if err != nil {
			return "", err
		}
		return m.Text(v.Str()), nil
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

func TestBase64DecodeForgiving(t *testing.T) {
	// Expectations follow the WHATWG forgiving-base64 decode algorithm.
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "", true},
		{"YQ==", "a", true},
		{"YQ", "a", true},
		{" Y Q\t=\n= ", "a", true},
		{"YR==", "a", true},
		{"YWJj", "abc", true},
		{"YQ=", "", false},
		{"YQ===", "", false},
		{"Y=Q=", "", false},
		{"Y", "", false},
		{"YWJjZ", "", false},
		{"YW-j", "", false},
		{"éééé", "", false},
	}
	for _, c := range cases {
		got, ok := Base64Decode(c.in)
		if ok != c.ok || (ok && string(got) != c.want) {
			t.Errorf("Base64Decode(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// TestTypedProtoProps holds typedProtoProps to the properties setupTyped
// defines, so the reserved list is exactly as long as each prototype.
func TestTypedProtoProps(t *testing.T) {
	m := setupVM(t)
	for _, e := range TypedElems {
		props := m.Heap.Get(m.Realm.BytesProtos[e.Code()]).Props.List
		if len(props) != typedProtoProps(e) {
			t.Errorf("%s.prototype has %d properties, typedProtoProps says %d", e.Name(), len(props), typedProtoProps(e))
		}
	}
}
