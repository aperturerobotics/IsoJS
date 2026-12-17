package buffer_test

import (
	"github.com/aperturerobotics/isojs/builtins/object"
	"math"
	"math/big"
	"strconv"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/builtins/bigint"
	"github.com/aperturerobotics/isojs/builtins/buffer"
	"github.com/aperturerobotics/isojs/vm"
)

func setupVM() *vm.VM {
	// Initialize VM with Object, BigInt and Node Buffer built-ins.
	v := vm.NewDefault()
	object.Install(v)
	bigint.Setup(v)
	buffer.Setup(v)
	return v
}

func TestBufferEncodingsAndStatics(t *testing.T) {
	// Verify utf8, hex, base64, base64url, latin1, ascii, and utf16le round-trips.
	v := setupVM()
	ctor := v.GetGlobal("Buffer")

	buf, err := v.CallMethod(ctor, "from", v.StrVal("hello world"), v.StrVal("utf8"))
	if err != nil {
		t.Fatalf("Buffer.from utf8 failed: %v", err)
	}
	isBuf, _ := v.CallMethod(ctor, "isBuffer", buf)
	if !isBuf.Bool {
		t.Fatalf("expected Buffer.isBuffer to be true")
	}

	hexVal, err := v.CallMethod(buf, "toString", v.StrVal("hex"))
	if err != nil || v.Text(hexVal.Str()) != "68656c6c6f20776f726c64" {
		t.Fatalf("toString('hex') = %v, %v", hexVal, err)
	}
	b64Val, err := v.CallMethod(buf, "toString", v.StrVal("base64"))
	if err != nil || v.Text(b64Val.Str()) != "aGVsbG8gd29ybGQ=" {
		t.Fatalf("toString('base64') = %v, %v", b64Val, err)
	}
	b64URLVal, err := v.CallMethod(buf, "toString", v.StrVal("base64url"))
	if err != nil || v.Text(b64URLVal.Str()) != "aGVsbG8gd29ybGQ" {
		t.Fatalf("toString('base64url') = %v, %v", b64URLVal, err)
	}

	fromHex, err := v.CallMethod(ctor, "from", hexVal, v.StrVal("hex"))
	if err != nil {
		t.Fatalf("Buffer.from hex failed: %v", err)
	}
	eq, err := v.CallMethod(buf, "equals", fromHex)
	if err != nil || !eq.Bool {
		t.Fatalf("expected round-tripped hex Buffer to equal original")
	}

	// Unknown encoding must throw ERR_UNKNOWN_ENCODING.
	if _, err := v.CallMethod(ctor, "from", v.StrVal("abc"), v.StrVal("bogus")); err == nil {
		t.Fatalf("expected error for unknown encoding")
	}
}

func TestBufferAllocConcatSliceWriteSearchSwap(t *testing.T) {
	// Exercise alloc, concat, shared-memory slice, write, indexOf/lastIndexOf, and swap16/32/64.
	v := setupVM()
	ctor := v.GetGlobal("Buffer")

	a, err := v.CallMethod(ctor, "alloc", vm.NumVal(4), v.StrVal("ab"))
	if err != nil {
		t.Fatalf("Buffer.alloc failed: %v", err)
	}
	if s, _ := v.CallMethod(a, "toString"); v.Text(s.Str()) != "abab" {
		t.Fatalf("alloc fill = %q, want abab", v.Text(s.Str()))
	}

	b, _ := v.CallMethod(ctor, "from", v.StrVal("cd"))
	joined, err := v.CallMethod(ctor, "concat", v.NewArray([]vm.Value{a, b}))
	if err != nil {
		t.Fatalf("Buffer.concat failed: %v", err)
	}
	if s, _ := v.CallMethod(joined, "toString"); v.Text(s.Str()) != "ababcd" {
		t.Fatalf("concat = %q, want ababcd", v.Text(s.Str()))
	}

	// Shared slice mutation reflects in parent.
	sub, _ := v.CallMethod(joined, "subarray", vm.NumVal(2), vm.NumVal(4))
	if _, err := v.CallMethod(sub, "write", v.StrVal("XY")); err != nil {
		t.Fatalf("sub.write failed: %v", err)
	}
	if s, _ := v.CallMethod(joined, "toString"); v.Text(s.Str()) != "abXYcd" {
		t.Fatalf("after subarray write = %q, want abXYcd", v.Text(s.Str()))
	}

	// indexOf and swap16.
	idx, _ := v.CallMethod(joined, "indexOf", v.StrVal("XY"))
	if idx.Num != 2 {
		t.Fatalf("indexOf('XY') = %v, want 2", idx.Num)
	}
	if _, err := v.CallMethod(joined, "swap16"); err != nil {
		t.Fatalf("swap16 failed: %v", err)
	}
	if s, _ := v.CallMethod(joined, "toString"); v.Text(s.Str()) != "baYXdc" {
		t.Fatalf("after swap16 = %q, want baYXdc", v.Text(s.Str()))
	}
}

func TestBufferNumericReadWrite(t *testing.T) {
	// Exercise fixed-width integers, floats, variable-width ints, and 64-bit BigInts.
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	buf, _ := v.CallMethod(ctor, "alloc", vm.NumVal(16))

	if nextOff, err := v.CallMethod(buf, "writeInt32BE", vm.NumVal(-123456), vm.NumVal(0)); err != nil || nextOff.Num != 4 {
		t.Fatalf("writeInt32BE = %v, %v", nextOff, err)
	}
	if got, err := v.CallMethod(buf, "readInt32BE", vm.NumVal(0)); err != nil || got.Num != -123456 {
		t.Fatalf("readInt32BE = %v, %v", got, err)
	}

	if _, err := v.CallMethod(buf, "writeDoubleLE", vm.NumVal(3.14159265), vm.NumVal(4)); err != nil {
		t.Fatalf("writeDoubleLE failed: %v", err)
	}
	if got, err := v.CallMethod(buf, "readDoubleLE", vm.NumVal(4)); err != nil || got.Num != 3.14159265 {
		t.Fatalf("readDoubleLE = %v, %v", got, err)
	}

	// BigInt 64-bit read/write.
	bigVal := bigint.BigSmall(v, -9007199254740993)
	if _, err := v.CallMethod(buf, "writeBigInt64LE", bigVal, vm.NumVal(8)); err != nil {
		t.Fatalf("writeBigInt64LE failed: %v", err)
	}
	if got, err := v.CallMethod(buf, "readBigInt64LE", vm.NumVal(8)); err != nil || v.BigOf(got).Int().Text(10) != "-9007199254740993" {
		t.Fatalf("readBigInt64LE = %v, %v", got, err)
	}

	// Out-of-bounds offset must fail with ERR_OUT_OF_RANGE.
	if _, err := v.CallMethod(buf, "readUInt32BE", vm.NumVal(14)); err == nil {
		t.Fatalf("expected out-of-range error")
	}
}

func TestBufferAllEncodingsAndConstructors(t *testing.T) {
	// Exercise all supported encodings, constructors, and static helper methods.
	v := setupVM()
	ctor := v.GetGlobal("Buffer")

	// Buffer.isEncoding checks valid and invalid names.
	for _, enc := range []string{"utf8", "utf-8", "hex", "base64", "base64url", "latin1", "binary", "ascii", "utf16le", "ucs2"} {
		ok, err := v.CallMethod(ctor, "isEncoding", v.StrVal(enc))
		if err != nil || !ok.Bool {
			t.Fatalf("isEncoding(%q) = %v, %v; want true", enc, ok, err)
		}
	}
	if ok, err := v.CallMethod(ctor, "isEncoding", v.StrVal("nope")); err != nil || ok.Bool {
		t.Fatalf("isEncoding('nope') = %v, %v; want false", ok, err)
	}

	// Round-trip latin1, ascii, utf16le, and base64url.
	for _, enc := range []string{"latin1", "ascii", "utf16le", "base64", "base64url"} {
		src := "Hello123"
		if enc == "base64" {
			src = "SGVsbG8="
		} else if enc == "base64url" {
			src = "SGVsbG8"
		}
		b, err := v.CallMethod(ctor, "from", v.StrVal(src), v.StrVal(enc))
		if err != nil {
			t.Fatalf("Buffer.from(%q, %q) failed: %v", src, enc, err)
		}
		out, err := v.CallMethod(b, "toString", v.StrVal(enc))
		if err != nil || v.Text(out.Str()) != src {
			t.Fatalf("round-trip %s: got %q, %v; want %q", enc, v.Text(out.Str()), err, src)
		}
	}

	// Buffer.byteLength across encodings and Buffer input.
	if bl, err := v.CallMethod(ctor, "byteLength", v.StrVal("abcd"), v.StrVal("hex")); err != nil || bl.Num != 2 {
		t.Fatalf("byteLength hex = %v, %v; want 2", bl, err)
	}
	if bl, err := v.CallMethod(ctor, "byteLength", v.StrVal("ab"), v.StrVal("utf16le")); err != nil || bl.Num != 4 {
		t.Fatalf("byteLength utf16le = %v, %v; want 4", bl, err)
	}

	// Buffer.of, Buffer.from(array), Buffer.from(buffer), Buffer.copyBytesFrom, Buffer(...).
	fromOf, err := v.CallMethod(ctor, "of", vm.NumVal(65), vm.NumVal(66), vm.NumVal(67))
	if err != nil {
		t.Fatalf("Buffer.of failed: %v", err)
	}
	if s, _ := v.CallMethod(fromOf, "toString"); v.Text(s.Str()) != "ABC" {
		t.Fatalf("Buffer.of = %q, want ABC", v.Text(s.Str()))
	}
	fromArr, err := v.CallMethod(ctor, "from", v.NewArray([]vm.Value{vm.NumVal(120), vm.NumVal(121)}))
	if err != nil {
		t.Fatalf("Buffer.from(array) failed: %v", err)
	}
	if s, _ := v.CallMethod(fromArr, "toString"); v.Text(s.Str()) != "xy" {
		t.Fatalf("Buffer.from(array) = %q, want xy", v.Text(s.Str()))
	}

	copied, err := v.CallMethod(ctor, "copyBytesFrom", fromOf, vm.NumVal(1), vm.NumVal(2))
	if err != nil {
		t.Fatalf("Buffer.copyBytesFrom failed: %v", err)
	}
	if s, _ := v.CallMethod(copied, "toString"); v.Text(s.Str()) != "BC" {
		t.Fatalf("copyBytesFrom = %q, want BC", v.Text(s.Str()))
	}
	if _, err := v.CallMethod(ctor, "from", vm.NumVal(42)); err == nil {
		t.Fatalf("expected Buffer.from(number) to fail")
	}

	// Buffer(size) is refused as psychoscript refuses it; allocUnsafe,
	// allocUnsafeSlow and concat with totalLength.
	_, err = v.Invoke(ctor, vm.UndefVal(), []vm.Value{vm.NumVal(3)})
	wantErr(t, err, "Received a number")
	unsafeBuf, err := v.CallMethod(ctor, "allocUnsafe", vm.NumVal(5))
	if err != nil {
		t.Fatalf("allocUnsafe failed: %v", err)
	}
	if _, err := v.CallMethod(ctor, "allocUnsafeSlow", vm.NumVal(4)); err != nil {
		t.Fatalf("allocUnsafeSlow failed: %v", err)
	}

	joined, err := v.CallMethod(ctor, "concat", v.NewArray([]vm.Value{fromOf, fromArr}), vm.NumVal(4))
	if err != nil {
		t.Fatalf("concat with totalLength failed: %v", err)
	}
	if s, _ := v.CallMethod(joined, "toString"); v.Text(s.Str()) != "ABCx" {
		t.Fatalf("concat(4) = %q, want ABCx", v.Text(s.Str()))
	}
	_ = unsafeBuf
}

func TestBufferPrototypeMethods(t *testing.T) {
	// Exercise compare, toJSON, slice, lastIndexOf, includes, fill, copy, swap32, and swap64.
	v := setupVM()
	ctor := v.GetGlobal("Buffer")

	a, _ := v.CallMethod(ctor, "from", v.StrVal("abcabc"))
	b, _ := v.CallMethod(ctor, "from", v.StrVal("abcabd"))

	if cmp, err := v.CallMethod(ctor, "compare", a, b); err != nil || cmp.Num != -1 {
		t.Fatalf("Buffer.compare = %v, %v; want -1", cmp, err)
	}
	if cmp, err := v.CallMethod(a, "compare", b, vm.NumVal(0), vm.NumVal(3), vm.NumVal(0), vm.NumVal(3)); err != nil || cmp.Num != 0 {
		t.Fatalf("a.compare slice = %v, %v; want 0", cmp, err)
	}

	// toJSON returns {type: "Buffer", data: [...]}.
	jsonObj, err := v.CallMethod(a, "toJSON")
	if err != nil || jsonObj.Kind != vm.KindObj {
		t.Fatalf("toJSON failed: %v, %v", jsonObj, err)
	}
	if typ, err := v.Get(jsonObj.Obj(), v.Atoms.Intern("type")); err != nil || v.Text(typ.Str()) != "Buffer" {
		t.Fatalf("toJSON.type = %v, %v", typ, err)
	}

	// slice with negative indices and toString with start/end.
	sl, err := v.CallMethod(a, "slice", vm.NumVal(-3))
	if err != nil {
		t.Fatalf("slice(-3) failed: %v", err)
	}
	if s, _ := v.CallMethod(sl, "toString", v.StrVal("utf8"), vm.NumVal(1), vm.NumVal(3)); v.Text(s.Str()) != "bc" {
		t.Fatalf("slice(-3).toString(1,3) = %q, want bc", v.Text(s.Str()))
	}

	// lastIndexOf and includes with string, number, and Buffer needles.
	if idx, err := v.CallMethod(a, "lastIndexOf", v.StrVal("abc")); err != nil || idx.Num != 3 {
		t.Fatalf("lastIndexOf('abc') = %v, %v; want 3", idx, err)
	}
	if idx, err := v.CallMethod(a, "lastIndexOf", vm.NumVal('b')); err != nil || idx.Num != 4 {
		t.Fatalf("lastIndexOf('b') = %v, %v; want 4", idx, err)
	}
	if inc, err := v.CallMethod(a, "includes", v.StrVal("cab")); err != nil || !inc.Bool {
		t.Fatalf("includes('cab') = %v, %v; want true", inc, err)
	}
	if inc, err := v.CallMethod(a, "includes", v.StrVal("zzz")); err != nil || inc.Bool {
		t.Fatalf("includes('zzz') = %v, %v; want false", inc, err)
	}

	// fill and copy.
	dst, _ := v.CallMethod(ctor, "alloc", vm.NumVal(6))
	if _, err := v.CallMethod(dst, "fill", v.StrVal("z"), vm.NumVal(1), vm.NumVal(5)); err != nil {
		t.Fatalf("fill failed: %v", err)
	}
	if n, err := v.CallMethod(a, "copy", dst, vm.NumVal(2), vm.NumVal(0), vm.NumVal(3)); err != nil || n.Num != 3 {
		t.Fatalf("copy = %v, %v; want 3", n, err)
	}
	if s, _ := v.CallMethod(dst, "toString", v.StrVal("utf8"), vm.NumVal(1), vm.NumVal(5)); v.Text(s.Str()) != "zabc" {
		t.Fatalf("after fill+copy = %q, want zabc", v.Text(s.Str()))
	}

	// swap32 and swap64 plus invalid length errors.
	s32, _ := v.CallMethod(ctor, "from", v.StrVal("1234"))
	if _, err := v.CallMethod(s32, "swap32"); err != nil {
		t.Fatalf("swap32 failed: %v", err)
	}
	if s, _ := v.CallMethod(s32, "toString"); v.Text(s.Str()) != "4321" {
		t.Fatalf("after swap32 = %q, want 4321", v.Text(s.Str()))
	}
	s64, _ := v.CallMethod(ctor, "from", v.StrVal("12345678"))
	if _, err := v.CallMethod(s64, "swap64"); err != nil {
		t.Fatalf("swap64 failed: %v", err)
	}
	if s, _ := v.CallMethod(s64, "toString"); v.Text(s.Str()) != "87654321" {
		t.Fatalf("after swap64 = %q, want 87654321", v.Text(s.Str()))
	}
	odd, _ := v.CallMethod(ctor, "alloc", vm.NumVal(3))
	if _, err := v.CallMethod(odd, "swap16"); err == nil {
		t.Fatalf("expected swap16 error on odd length")
	}
}

func TestBufferAllNumericReadWrite(t *testing.T) {
	// Exercise 8/16/32-bit, variable-width 1..6 byte, float, double, and 64-bit BigInt methods.
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	buf, _ := v.CallMethod(ctor, "alloc", vm.NumVal(32))

	intCases := []struct {
		write, read string
		val         float64
	}{
		{"writeInt8", "readInt8", -120},
		{"writeUInt8", "readUInt8", 250},
		{"writeInt16LE", "readInt16LE", -12345},
		{"writeInt16BE", "readInt16BE", -23456},
		{"writeUInt16LE", "readUInt16LE", 54321},
		{"writeUInt16BE", "readUInt16BE", 61234},
		{"writeInt32LE", "readInt32LE", -123456789},
		{"writeUInt32LE", "readUInt32LE", 3000000000},
		{"writeUInt32BE", "readUInt32BE", 3123456789},
		{"writeFloatLE", "readFloatLE", 1.5},
		{"writeFloatBE", "readFloatBE", -2.25},
		{"writeDoubleBE", "readDoubleBE", -123.456},
	}
	for _, tc := range intCases {
		if _, err := v.CallMethod(buf, tc.write, vm.NumVal(tc.val), vm.NumVal(0)); err != nil {
			t.Fatalf("%s(%v) failed: %v", tc.write, tc.val, err)
		}
		got, err := v.CallMethod(buf, tc.read, vm.NumVal(0))
		if err != nil || got.Num != tc.val {
			t.Fatalf("%s = %v, %v; want %v", tc.read, got, err, tc.val)
		}
	}

	// Variable-width IntLE/IntBE/UIntLE/UIntBE (3 bytes) and invalid byteLength.
	if _, err := v.CallMethod(buf, "writeIntLE", vm.NumVal(-50000), vm.NumVal(0), vm.NumVal(3)); err != nil {
		t.Fatalf("writeIntLE failed: %v", err)
	}
	if got, err := v.CallMethod(buf, "readIntLE", vm.NumVal(0), vm.NumVal(3)); err != nil || got.Num != -50000 {
		t.Fatalf("readIntLE = %v, %v; want -50000", got, err)
	}
	if _, err := v.CallMethod(buf, "writeUIntBE", vm.NumVal(0x123456), vm.NumVal(0), vm.NumVal(3)); err != nil {
		t.Fatalf("writeUIntBE failed: %v", err)
	}
	if got, err := v.CallMethod(buf, "readUIntBE", vm.NumVal(0), vm.NumVal(3)); err != nil || got.Num != 0x123456 {
		t.Fatalf("readUIntBE = %v, %v; want 0x123456", got, err)
	}
	if _, err := v.CallMethod(buf, "readUIntLE", vm.NumVal(0), vm.NumVal(7)); err == nil {
		t.Fatalf("expected error for byteLength 7")
	}

	// BigInt64BE and BigUInt64LE/BE plus out-of-range BigInt error.
	negBig := bigint.BigSmall(v, -123456789012345)
	if _, err := v.CallMethod(buf, "writeBigInt64BE", negBig, vm.NumVal(0)); err != nil {
		t.Fatalf("writeBigInt64BE failed: %v", err)
	}
	if got, err := v.CallMethod(buf, "readBigInt64BE", vm.NumVal(0)); err != nil || v.BigOf(got).Int().Text(10) != "-123456789012345" {
		t.Fatalf("readBigInt64BE = %v, %v", got, err)
	}
	posBig := bigint.BigSmall(v, 987654321098765)
	if _, err := v.CallMethod(buf, "writeBigUInt64LE", posBig, vm.NumVal(8)); err != nil {
		t.Fatalf("writeBigUInt64LE failed: %v", err)
	}
	if got, err := v.CallMethod(buf, "readBigUInt64LE", vm.NumVal(8)); err != nil || v.BigOf(got).Int().Text(10) != "987654321098765" {
		t.Fatalf("readBigUInt64LE = %v, %v", got, err)
	}
	if _, err := v.CallMethod(buf, "writeBigUInt64BE", posBig, vm.NumVal(16)); err != nil {
		t.Fatalf("writeBigUInt64BE failed: %v", err)
	}

	if got, err := v.CallMethod(buf, "readBigUInt64BE", vm.NumVal(16)); err != nil || v.BigOf(got).Int().Text(10) != "987654321098765" {
		t.Fatalf("readBigUInt64BE = %v, %v", got, err)
	}
	if _, err := v.CallMethod(buf, "writeBigUInt64LE", negBig, vm.NumVal(0)); err == nil {
		t.Fatalf("expected range error writing negative BigInt to BigUInt64")
	}
	if _, err := v.CallMethod(buf, "writeUInt8", vm.NumVal(300), vm.NumVal(0)); err == nil {
		t.Fatalf("expected range error writing 300 to UInt8")
	}
}

// ---------- shared helpers ----------

// mustCall invokes recv[name](...args) and fails the test on error.
func mustCall(t *testing.T, v *vm.VM, recv vm.Value, name string, args ...vm.Value) vm.Value {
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

// hexOf returns the hex encoding of a Buffer's bytes.
func hexOf(t *testing.T, v *vm.VM, buf vm.Value) string {
	t.Helper()
	return v.Text(mustCall(t, v, buf, "toString", v.StrVal("hex")).Str())
}

// bufFrom builds a Buffer from a string in the given encoding.
func bufFrom(t *testing.T, v *vm.VM, s, enc string) vm.Value {
	t.Helper()
	return mustCall(t, v, v.GetGlobal("Buffer"), "from", v.StrVal(s), v.StrVal(enc))
}

// protoFn fetches Buffer.prototype[name] for calls with a foreign receiver.
func protoFn(t *testing.T, v *vm.VM, name string) vm.Value {
	t.Helper()
	f, err := v.Get(v.Realm.BufferProto, v.Atoms.Intern(name))
	if err != nil || !v.IsCallable(f) {
		t.Fatalf("Buffer.prototype.%s missing", name)
	}
	return f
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

// arrayLike returns a plain object with a length and indexed properties.
func arrayLike(v *vm.VM, length vm.Value, items ...vm.Value) vm.Value {
	o := v.Plain(v.Realm.ObjectProto)
	v.Define(o, v.Names.Length, length)
	for i, it := range items {
		v.Define(o, v.Atoms.Intern(strconv.Itoa(i)), it)
	}
	return vm.ObjVal(o)
}

// ---------- construction ----------

func TestBufferFromEncodings(t *testing.T) {
	v := setupVM()
	for _, tc := range []struct {
		in, enc, want string
	}{
		{"héllo", "utf8", "68c3a96c6c6f"},
		{"héllo", "utf-8", "68c3a96c6c6f"},
		{"DEADbeef", "hex", "deadbeef"},
		{"abc", "hex", "ab"},
		{"12zz34", "hex", "12"},
		{"/+8=", "base64", "ffef"},
		{"_-8", "base64url", "ffef"},
		{"ÿé", "latin1", "ffe9"},
		{"ÿé", "binary", "ffe9"},
		{"Aé", "ascii", "41e9"},
		{"Ā€", "ucs2", "0001ac20"},
		{"a😀", "utf16le", "61003dd800de"},
		{"hi", "UTF-16LE", "68006900"},
	} {
		if got := hexOf(t, v, bufFrom(t, v, tc.in, tc.enc)); got != tc.want {
			t.Fatalf("Buffer.from(%q, %q) = %s, want %s", tc.in, tc.enc, got, tc.want)
		}
	}
}

func TestBufferToStringDecodings(t *testing.T) {
	v := setupVM()
	raw := mustCall(t, v, v.GetGlobal("Buffer"), "from", v.NewArray([]vm.Value{
		vm.NumVal(0x41), vm.NumVal(0xe9), vm.NumVal(0xff), vm.NumVal(0x42), vm.NumVal(0x00),
	}))
	for _, tc := range []struct {
		enc, want string
	}{
		{"utf8", "A��B\x00"},
		{"latin1", "AéÿB\x00"},
		{"ascii", "Ai\x7fB\x00"},
		{"hex", "41e9ff4200"},
		{"base64", "Qen/QgA="},
		{"base64url", "Qen_QgA"},
		{"utf16le", "䋿"},
	} {
		if got := v.Text(mustCall(t, v, raw, "toString", v.StrVal(tc.enc)).Str()); got != tc.want {
			t.Fatalf("toString(%q) = %q, want %q", tc.enc, got, tc.want)
		}
	}

	// A valid sequence after invalid bytes still decodes.
	mixed := v.NewBytes([]byte{0xff, 0xe2, 0x82, 0xac}, true)
	if got := v.Text(mustCall(t, v, mixed, "toString").Str()); got != "�€" {
		t.Fatalf("utf8 recovery = %q", got)
	}

	// Bounds clamp and swap to an empty result.
	for _, tc := range []struct {
		start, end vm.Value
		want       string
	}{
		{vm.NumVal(-2), vm.UndefVal(), "41e9ff4200"},
		{vm.NumVal(math.Inf(-1)), vm.NumVal(1), "41"},
		{vm.NumVal(3), vm.NumVal(math.Inf(1)), "4200"},
		{vm.NumVal(-100), vm.NumVal(100), "41e9ff4200"},
		{vm.NumVal(4), vm.NumVal(2), ""},
		{vm.NumVal(math.NaN()), vm.NumVal(1), "41"},
	} {
		got := mustCall(t, v, raw, "toString", v.StrVal("hex"), tc.start, tc.end)
		if v.Text(got.Str()) != tc.want {
			t.Fatalf("toString(hex, %v, %v) = %q, want %q", tc.start, tc.end, v.Text(got.Str()), tc.want)
		}
	}

	_, err := v.CallMethod(raw, "toString", v.StrVal("nope"))
	wantErr(t, err, "Unknown encoding: nope")
	_, err = v.CallMethod(raw, "toString", throwingObj(v))
	wantErr(t, err, "boom")
	_, err = v.CallMethod(raw, "toString", v.StrVal("hex"), throwingObj(v))
	wantErr(t, err, "boom")
	_, err = v.CallMethod(raw, "toString", v.StrVal("hex"), vm.NumVal(0), throwingObj(v))
	wantErr(t, err, "boom")
}

func TestBufferFromArraysAndViews(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")

	// Arrays wrap values with ToUint8 and leave holes as zero.
	arr := v.NewArray([]vm.Value{vm.NumVal(257), vm.NumVal(-1), vm.UninitVal(), v.StrVal("16"), vm.NumVal(math.NaN())})
	if got := hexOf(t, v, mustCall(t, v, ctor, "from", arr)); got != "01ff001000" {
		t.Fatalf("Buffer.from(array) = %s", got)
	}
	_, err := v.CallMethod(ctor, "from", v.NewArray([]vm.Value{throwingObj(v)}))
	wantErr(t, err, "boom")

	// Array-like objects read length and indexed elements.
	like := arrayLike(v, vm.NumVal(3.7), vm.NumVal(65), v.StrVal("66"))
	if got := hexOf(t, v, mustCall(t, v, ctor, "from", like)); got != "414200" {
		t.Fatalf("Buffer.from(array-like) = %s", got)
	}
	_, err = v.CallMethod(ctor, "from", arrayLike(v, vm.NumVal(1), throwingObj(v)))
	wantErr(t, err, "boom")
	// A negative or NaN length is 0; a length that is not a number refuses
	// the object.
	for _, n := range []vm.Value{vm.NumVal(-1), vm.NumVal(math.NaN())} {
		if got := hexOf(t, v, mustCall(t, v, ctor, "from", arrayLike(v, n))); got != "" {
			t.Fatalf("Buffer.from(length %v) = %s", n, got)
		}
	}
	for _, bad := range []vm.Value{v.StrVal("2"), vm.UndefVal()} {
		_, err = v.CallMethod(ctor, "from", arrayLike(v, bad))
		wantErr(t, err, "Received a data object")
	}

	// A throwing length getter reads as no length.
	getterObj := v.Plain(v.Realm.ObjectProto)
	v.DefineGetter(getterObj, v.Names.Length, v.NativeFunction("length", 0, func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.UndefVal(), v.ThrowTypeError("no length")
	}, vm.UndefVal()))
	_, err = v.CallMethod(ctor, "from", vm.ObjVal(getterObj))
	wantErr(t, err, "Received a data object")

	// Copying a Buffer or Uint8Array yields independent storage.
	src := bufFrom(t, v, "abc", "utf8")
	cp := mustCall(t, v, ctor, "from", src)
	mustCall(t, v, src, "fill", vm.NumVal(0))
	if got := hexOf(t, v, cp); got != "616263" {
		t.Fatalf("Buffer.from(buffer) should copy, got %s", got)
	}
	u8 := v.NewBytes([]byte{9, 8}, false)
	if got := hexOf(t, v, mustCall(t, v, ctor, "from", u8)); got != "0908" {
		t.Fatalf("Buffer.from(Uint8Array) = %s", got)
	}

	// Copies of a subarray respect the view's byte offset and length.
	whole := bufFrom(t, v, "00112233", "hex")
	sub := mustCall(t, v, whole, "subarray", vm.NumVal(1), vm.NumVal(3))
	if got := hexOf(t, v, mustCall(t, v, ctor, "from", sub)); got != "1122" {
		t.Fatalf("Buffer.from(subarray) = %s", got)
	}
}

func TestBufferFromRejectsUnsupportedValues(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	prefix := "The first argument must be of type string or an instance of Buffer, Uint8Array, or Array or an Array-like Object. Received "
	for _, tc := range []struct {
		in   vm.Value
		want string
	}{
		{vm.UndefVal(), "undefined"},
		{vm.NullVal(), "null"},
		{vm.BoolVal(true), "a boolean"},
		{vm.NumVal(1.5), "a number"},
		{bigint.BigSmall(v, -7), "a bigint"},
	} {
		_, err := v.CallMethod(ctor, "from", tc.in)
		wantErr(t, err, prefix+tc.want)
	}

	// Strings are summarized in the messages of the range validators.
	buf := bufFrom(t, v, "ab", "utf8")
	_, err := v.CallMethod(buf, "write", v.StrVal("x"), v.StrVal("short"))
	wantErr(t, err, "Unknown encoding: short")
	_, err = v.CallMethod(buf, "fill", vm.NumVal(1), vm.NumVal(0), vm.BoolVal(true))
	wantErr(t, err, "The \"end\" argument must be of type number. Received type boolean (true)")
	_, err = v.CallMethod(buf, "copy", buf, arrayLike(v, vm.NumVal(0)))
	wantErr(t, err, "The \"targetStart\" argument must be of type number. Received an instance of Object")
	_, err = v.CallMethod(buf, "readUInt8", v.StrVal(strings.Repeat("x", 40)))
	wantErr(t, err, "Received type string ('"+strings.Repeat("x", 25)+"...')")

	_, err = v.CallMethod(ctor, "from", v.StrVal("abc"), v.StrVal("utf32"))
	wantErr(t, err, "Unknown encoding: utf32")
	_, err = v.CallMethod(ctor, "from", v.StrVal("abc"), throwingObj(v))
	wantErr(t, err, "boom")
}

func TestBufferCallAndSizeValidation(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	call := func(args ...vm.Value) (vm.Value, error) {
		return v.Invoke(ctor, vm.UndefVal(), args)
	}

	_, err := call(vm.NumVal(2.9))
	wantErr(t, err, "Received a number")
	if b, err := call(v.StrVal("6869"), v.StrVal("hex")); err != nil || hexOf(t, v, b) != "6869" {
		t.Fatalf("Buffer('6869', 'hex') = %v, %v", b, err)
	}
	_, err = call(vm.BoolVal(true))
	wantErr(t, err, "Received a boolean")

	// A size is any value whose number is an integer within the array
	// limit; it is shown as its string when refused.
	tooBig := float64(v.MaxArrayLength()) + 1
	for _, method := range []string{"alloc", "allocUnsafe", "allocUnsafeSlow"} {
		for _, n := range []float64{-1, 3.5, math.NaN(), tooBig} {
			_, err := v.CallMethod(ctor, method, vm.NumVal(n))
			wantErr(t, err, "The argument 'size' is invalid. Received "+vm.NumToString(n))
		}
		if b := mustCall(t, v, ctor, method, v.StrVal("4")); hexOf(t, v, b) != "00000000" {
			t.Fatalf("%s('4') = %s", method, hexOf(t, v, b))
		}
	}
}

func TestBufferAllocFill(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	pattern := bufFrom(t, v, "a1b2", "hex")
	for _, tc := range []struct {
		name string
		size float64
		fill vm.Value
		enc  vm.Value
		want string
	}{
		{"empty size", 0, v.StrVal("x"), vm.UndefVal(), ""},
		{"number", 3, vm.NumVal(0x1ff), vm.UndefVal(), "ffffff"},
		{"bool", 2, vm.BoolVal(true), vm.UndefVal(), "0101"},
		{"multi-byte string", 5, v.StrVal("é"), vm.UndefVal(), "c3a9c3a9c3"},
		{"hex string", 5, v.StrVal("0102"), v.StrVal("hex"), "0102010201"},
		{"base64 string", 4, v.StrVal("/w=="), v.StrVal("base64"), "ffffffff"},
		{"utf16le string", 6, v.StrVal("ab"), v.StrVal("utf16le"), "610062006100"},
		{"empty string zeroes", 3, v.StrVal(""), vm.UndefVal(), "000000"},
		{"invalid hex zeroes", 2, v.StrVal("zz"), v.StrVal("hex"), "0000"},
		{"buffer pattern", 5, pattern, vm.UndefVal(), "a1b2a1b2a1"},
		{"uint8array pattern", 3, v.NewBytes([]byte{7}, false), vm.UndefVal(), "070707"},
		{"empty buffer pattern", 2, v.NewBytes(nil, true), vm.UndefVal(), "0000"},
		{"object via valueOf", 2, arrayLike(v, vm.NumVal(0)), vm.UndefVal(), "0000"},
		{"null", 2, vm.NullVal(), vm.UndefVal(), "0000"},
	} {
		b, err := v.CallMethod(ctor, "alloc", vm.NumVal(tc.size), tc.fill, tc.enc)
		if err != nil {
			t.Fatalf("alloc %s: %v", tc.name, err)
		}
		if got := hexOf(t, v, b); got != tc.want {
			t.Fatalf("alloc %s = %s, want %s", tc.name, got, tc.want)
		}
	}

	_, err := v.CallMethod(ctor, "alloc", vm.NumVal(2), v.StrVal("a"), v.StrVal("bogus"))
	wantErr(t, err, "Unknown encoding: bogus")
	_, err = v.CallMethod(ctor, "alloc", vm.NumVal(2), throwingObj(v))
	wantErr(t, err, "boom")
	_, err = v.CallMethod(ctor, "alloc", vm.NumVal(2), bigint.BigSmall(v, 1))
	if err == nil {
		t.Fatalf("expected BigInt fill value to fail ToNumber")
	}
}

func TestBufferStaticHelpers(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	ab := bufFrom(t, v, "ab", "utf8")

	// Buffer.of coerces each argument.
	if got := hexOf(t, v, mustCall(t, v, ctor, "of", v.StrVal("1"), vm.NumVal(256), vm.BoolVal(true))); got != "010001" {
		t.Fatalf("Buffer.of = %s", got)
	}
	// An object is read as its number without calling its methods.
	if got := hexOf(t, v, mustCall(t, v, ctor, "of", throwingObj(v))); got != "00" {
		t.Fatalf("Buffer.of(object) = %s", got)
	}

	// byteLength accepts Buffers and strings, rejecting other values.
	if n := mustCall(t, v, ctor, "byteLength", ab); n.Num != 2 {
		t.Fatalf("byteLength(buf) = %v", n.Num)
	}
	if n := mustCall(t, v, ctor, "byteLength", v.StrVal("€")); n.Num != 3 {
		t.Fatalf("byteLength('€') = %v", n.Num)
	}

	// An unknown encoding counts as UTF-8, and any other value is measured
	// as its string.
	for _, tc := range []struct {
		args []vm.Value
		want float64
	}{
		{[]vm.Value{v.StrVal("€"), v.StrVal("bad")}, 3},
		{[]vm.Value{vm.NumVal(345)}, 3},
		{[]vm.Value{arrayLike(v, vm.NumVal(0))}, 15},
	} {
		if n := mustCall(t, v, ctor, "byteLength", tc.args...); n.Num != tc.want {
			t.Fatalf("byteLength(%v) = %v, want %v", tc.args, n.Num, tc.want)
		}
	}

	// isBuffer distinguishes Buffers from plain Uint8Arrays and primitives.
	for _, tc := range []struct {
		in   vm.Value
		want bool
	}{
		{ab, true},
		{v.NewBytes([]byte{1}, false), false},
		{arrayLike(v, vm.NumVal(0)), false},
		{v.StrVal("ab"), false},
	} {
		if got := mustCall(t, v, ctor, "isBuffer", tc.in); got.Bool != tc.want {
			t.Fatalf("isBuffer(%v) = %v, want %v", tc.in, got.Bool, tc.want)
		}
	}
	for _, tc := range []struct {
		in   vm.Value
		want bool
	}{
		{v.StrVal("UCS-2"), true},
		{v.StrVal("Latin1"), true},
		{v.StrVal(""), false},
		{vm.NumVal(1), false},
	} {
		if got := mustCall(t, v, ctor, "isEncoding", tc.in); got.Bool != tc.want {
			t.Fatalf("isEncoding(%v) = %v, want %v", tc.in, got.Bool, tc.want)
		}
	}
}

func TestBufferConcat(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	a := bufFrom(t, v, "0102", "hex")
	b := v.NewBytes([]byte{3}, false)

	for _, tc := range []struct {
		name  string
		total vm.Value
		want  string
	}{
		{"natural", vm.UndefVal(), "010203"},
		{"truncated", vm.NumVal(1), "01"},
		{"zero", vm.NumVal(0), ""},
		{"padded", vm.NumVal(5), "0102030000"},
	} {
		got := mustCall(t, v, ctor, "concat", v.NewArray([]vm.Value{a, b}), tc.total)
		if hexOf(t, v, got) != tc.want {
			t.Fatalf("concat %s = %s, want %s", tc.name, hexOf(t, v, got), tc.want)
		}
	}
	if got := mustCall(t, v, ctor, "concat", v.NewArray(nil)); hexOf(t, v, got) != "" {
		t.Fatalf("concat([]) should be empty")
	}

	for _, tc := range []struct {
		list  vm.Value
		total vm.Value
		want  string
	}{
		{v.StrVal("ab"), vm.UndefVal(), "Buffer.concat expects an array of Buffers, received a string."},
		{arrayLike(v, vm.NumVal(0)), vm.UndefVal(), "Buffer.concat expects an array of Buffers, received a data object."},
		{v.NewArray([]vm.Value{a, vm.NumVal(1)}), vm.UndefVal(), "Buffer.concat expects an array of Buffers, received a number in it."},
		{v.NewArray([]vm.Value{arrayLike(v, vm.NumVal(0))}), vm.UndefVal(), "Buffer.concat expects an array of Buffers, received a data object in it."},
		{v.NewArray([]vm.Value{a}), vm.NumVal(1.5), "The argument 'size' is invalid. Received 1.5"},
		{v.NewArray([]vm.Value{a}), vm.NumVal(-1), "The argument 'size' is invalid. Received -1"},
		{v.NewArray([]vm.Value{a}), vm.NumVal(math.Inf(1)), "The argument 'size' is invalid. Received Infinity"},
	} {
		_, err := v.CallMethod(ctor, "concat", tc.list, tc.total)
		wantErr(t, err, tc.want)
	}
}

func TestBufferCopyBytesFrom(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	src := v.NewBytes([]byte{1, 2, 3, 4}, false)

	for _, tc := range []struct {
		off, length vm.Value
		want        string
	}{
		{vm.UndefVal(), vm.UndefVal(), "01020304"},
		{vm.NumVal(2), vm.UndefVal(), "0304"},
		{vm.NumVal(1), vm.NumVal(100), "020304"},
		{vm.NumVal(4), vm.NumVal(1), ""},
		{vm.NumVal(10), vm.UndefVal(), ""},
		{vm.NumVal(0), vm.NumVal(0), ""},
	} {
		got := mustCall(t, v, ctor, "copyBytesFrom", src, tc.off, tc.length)
		if hexOf(t, v, got) != tc.want {
			t.Fatalf("copyBytesFrom(%v, %v) = %s, want %s", tc.off, tc.length, hexOf(t, v, got), tc.want)
		}
	}

	for _, tc := range []struct {
		view, off, length vm.Value
		want              string
	}{
		{vm.NumVal(1), vm.UndefVal(), vm.UndefVal(), "The \"view\" argument must be an instance of TypedArray. Received a number"},
		{arrayLike(v, vm.NumVal(0)), vm.UndefVal(), vm.UndefVal(), "The \"view\" argument must be an instance of TypedArray. Received a data object"},
		{src, v.StrVal("1"), vm.UndefVal(), "The \"offset\" argument must be of type number."},
		{src, vm.NumVal(0.5), vm.UndefVal(), "The value of \"offset\" is out of range. It must be an integer."},
		{src, vm.NumVal(-1), vm.UndefVal(), "The value of \"offset\" is out of range. It must be >= 0"},
		{src, vm.NumVal(0), vm.NumVal(math.NaN()), "The value of \"length\" is out of range. It must be an integer. Received NaN"},
	} {
		_, err := v.CallMethod(ctor, "copyBytesFrom", tc.view, tc.off, tc.length)
		wantErr(t, err, tc.want)
	}
}

// ---------- comparison and slicing ----------

func TestBufferCompareAndEquals(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	abc := bufFrom(t, v, "abc", "utf8")
	abd := bufFrom(t, v, "abd", "utf8")
	ab := v.NewBytes([]byte("ab"), false)

	for _, tc := range []struct {
		a, b vm.Value
		want float64
	}{
		{abc, abd, -1},
		{abd, abc, 1},
		{abc, bufFrom(t, v, "abc", "utf8"), 0},
		{ab, abc, -1},
	} {
		if got := mustCall(t, v, ctor, "compare", tc.a, tc.b); got.Num != tc.want {
			t.Fatalf("Buffer.compare = %v, want %v", got.Num, tc.want)
		}
	}
	for _, tc := range []struct {
		a, b vm.Value
		want string
	}{
		{vm.NullVal(), abc, "Buffer.compare expects two Buffers or Uint8Arrays."},
		{arrayLike(v, vm.NumVal(0)), abc, "Buffer.compare expects two Buffers or Uint8Arrays."},
		{abc, vm.BoolVal(false), "Buffer.compare expects two Buffers or Uint8Arrays."},
		{abc, arrayLike(v, vm.NumVal(0)), "Buffer.compare expects two Buffers or Uint8Arrays."},
	} {
		_, err := v.CallMethod(ctor, "compare", tc.a, tc.b)
		wantErr(t, err, tc.want)
	}

	// Instance compare with target/source windows.
	target := bufFrom(t, v, "xxabcxx", "utf8")
	for _, tc := range []struct {
		args []vm.Value
		want float64
	}{
		{[]vm.Value{target, vm.NumVal(2), vm.NumVal(5)}, 0},
		{[]vm.Value{target}, -1},
		{[]vm.Value{target, vm.NumVal(5), vm.NumVal(2)}, 1},
		{[]vm.Value{target, vm.NumVal(2), vm.NumVal(5), vm.NumVal(2), vm.NumVal(0)}, -1},
		{[]vm.Value{target, vm.NumVal(0), vm.NumVal(0), vm.NumVal(0), vm.NumVal(0)}, 0},
	} {
		if got := mustCall(t, v, abc, "compare", tc.args...); got.Num != tc.want {
			t.Fatalf("abc.compare(%v) = %v, want %v", tc.args[1:], got.Num, tc.want)
		}
	}
	_, err := v.CallMethod(abc, "compare", v.StrVal("abc"))
	wantErr(t, err, "The \"target\" argument must be an instance of Buffer or Uint8Array. Received a string")
	_, err = v.CallMethod(abc, "compare", arrayLike(v, vm.NumVal(0)))
	wantErr(t, err, "Received a data object")
	_, err = v.CallMethod(abc, "compare", target, vm.NumVal(-5))
	wantErr(t, err, "The value of \"targetStart\" is out of range. It must be >= 0 and <= 7. Received -5")

	// A window argument is never converted, so an object is refused.
	for i := 1; i <= 4; i++ {
		args := []vm.Value{target, vm.UndefVal(), vm.UndefVal(), vm.UndefVal(), vm.UndefVal()}
		args[i] = throwingObj(v)
		_, err := v.CallMethod(abc, "compare", args...)
		wantErr(t, err, "argument must be of type number. Received an instance of Object")
	}

	// equals accepts Uint8Arrays and rejects everything else.
	if got := mustCall(t, v, bufFrom(t, v, "ab", "utf8"), "equals", ab); !got.Bool {
		t.Fatalf("expected Buffer('ab').equals(Uint8Array('ab'))")
	}
	if got := mustCall(t, v, abc, "equals", abd); got.Bool {
		t.Fatalf("expected abc != abd")
	}
	_, err = v.CallMethod(abc, "equals", vm.UndefVal())
	wantErr(t, err, "The \"otherBuffer\" argument must be an instance of Buffer or Uint8Array. Received undefined")
	_, err = v.CallMethod(abc, "equals", arrayLike(v, vm.NumVal(0)))
	wantErr(t, err, "Received a data object")
}

func TestBufferSliceAndToJSON(t *testing.T) {
	v := setupVM()
	buf := bufFrom(t, v, "0011223344", "hex")
	for _, tc := range []struct {
		start, end vm.Value
		want       string
	}{
		{vm.UndefVal(), vm.UndefVal(), "0011223344"},
		{vm.NumVal(1), vm.NumVal(-1), "112233"},
		{vm.NumVal(-2), vm.UndefVal(), "3344"},
		{vm.NumVal(4), vm.NumVal(2), ""},
		{vm.NumVal(10), vm.UndefVal(), ""},
		{vm.NumVal(math.Inf(-1)), vm.NumVal(math.Inf(1)), "0011223344"},
	} {
		got := mustCall(t, v, buf, "slice", tc.start, tc.end)
		if hexOf(t, v, got) != tc.want {
			t.Fatalf("slice(%v, %v) = %s, want %s", tc.start, tc.end, hexOf(t, v, got), tc.want)
		}
	}

	// Nested slices share memory with the root.
	inner := mustCall(t, v, mustCall(t, v, buf, "slice", vm.NumVal(1)), "slice", vm.NumVal(1), vm.NumVal(2))
	mustCall(t, v, inner, "fill", vm.NumVal(0xee))
	if got := hexOf(t, v, buf); got != "0011ee3344" {
		t.Fatalf("nested slice write = %s", got)
	}

	_, err := v.CallMethod(buf, "slice", throwingObj(v))
	wantErr(t, err, "boom")
	_, err = v.CallMethod(buf, "slice", vm.NumVal(0), throwingObj(v))
	wantErr(t, err, "boom")

	j := mustCall(t, v, mustCall(t, v, buf, "slice", vm.NumVal(3)), "toJSON")
	data, err := v.Get(j.Obj(), v.Atoms.Intern("data"))
	if err != nil || !v.IsArray(data) {
		t.Fatalf("toJSON.data = %v, %v", data, err)
	}
	items := v.Obj(data.Obj()).Items
	if len(items) != 2 || items[0].Num != 0x33 || items[1].Num != 0x44 {
		t.Fatalf("toJSON.data = %v", items)
	}
}

func TestBufferMethodsRejectForeignReceiver(t *testing.T) {
	v := setupVM()
	for _, name := range []string{
		"toString", "toJSON", "slice", "equals", "compare", "indexOf", "lastIndexOf",
		"includes", "write", "fill", "copy", "swap16", "swap32", "swap64", "readUInt8", "writeUInt8",
	} {
		for _, recv := range []vm.Value{vm.NumVal(1), arrayLike(v, vm.NumVal(0))} {
			_, err := v.Invoke(protoFn(t, v, name), recv, []vm.Value{vm.NumVal(0)})
			wantErr(t, err, "Buffer.prototype."+name+" called on incompatible receiver")
		}
	}

	// Plain Uint8Arrays are accepted as receivers.
	u8 := v.NewBytes([]byte("hi"), false)
	got, err := v.Invoke(protoFn(t, v, "toString"), u8, nil)
	if err != nil || v.Text(got.Str()) != "hi" {
		t.Fatalf("toString on Uint8Array = %v, %v", got, err)
	}
}

// ---------- search ----------

func TestBufferIndexOf(t *testing.T) {
	v := setupVM()
	buf := bufFrom(t, v, "abcabc", "utf8")
	for _, tc := range []struct {
		name string
		args []vm.Value
		want float64
	}{
		{"string", []vm.Value{v.StrVal("bc")}, 1},
		{"string from offset", []vm.Value{v.StrVal("bc"), vm.NumVal(2)}, 4},
		{"negative offset", []vm.Value{v.StrVal("a"), vm.NumVal(-3)}, 3},
		{"very negative offset", []vm.Value{v.StrVal("a"), vm.NumVal(-100)}, 0},
		{"offset past end", []vm.Value{v.StrVal("a"), vm.NumVal(100)}, -1},
		{"needle longer than rest", []vm.Value{v.StrVal("abc"), vm.NumVal(4)}, -1},
		{"not found", []vm.Value{v.StrVal("zz")}, -1},
		{"number wraps to byte", []vm.Value{vm.NumVal(0x163)}, 2},
		{"buffer needle", []vm.Value{bufFrom(t, v, "ca", "utf8")}, 2},
		{"uint8array needle", []vm.Value{v.NewBytes([]byte("cab"), false)}, 2},
		{"empty needle", []vm.Value{v.StrVal("")}, 0},
		{"empty needle with offset", []vm.Value{v.StrVal(""), vm.NumVal(4)}, 4},
		{"empty needle clamps offset", []vm.Value{v.StrVal(""), vm.NumVal(100)}, 6},
		{"encoding in offset slot", []vm.Value{v.StrVal("6361"), v.StrVal("hex")}, 2},
		{"encoding argument", []vm.Value{v.StrVal("YmM="), vm.NumVal(3), v.StrVal("base64")}, 4},
	} {
		if got := mustCall(t, v, buf, "indexOf", tc.args...); got.Num != tc.want {
			t.Fatalf("indexOf %s = %v, want %v", tc.name, got.Num, tc.want)
		}
	}

	// utf16le needles match on their encoded bytes.
	wide := bufFrom(t, v, "abcb", "utf16le")
	if got := mustCall(t, v, wide, "indexOf", v.StrVal("b"), vm.NumVal(0), v.StrVal("utf16le")); got.Num != 2 {
		t.Fatalf("utf16le indexOf = %v, want 2", got.Num)
	}
	if got := mustCall(t, v, wide, "lastIndexOf", v.StrVal("b"), v.StrVal("ucs2")); got.Num != 6 {
		t.Fatalf("utf16le lastIndexOf = %v, want 6", got.Num)
	}

	for _, tc := range []struct {
		args []vm.Value
		want string
	}{
		{[]vm.Value{vm.BoolVal(true)}, "The \"value\" argument must be one of type number or string or an instance of Buffer or Uint8Array. Received a boolean"},
		{[]vm.Value{arrayLike(v, vm.NumVal(0))}, "Received a data object"},
		{[]vm.Value{v.StrVal("a"), vm.NumVal(0), v.StrVal("klingon")}, "Unknown encoding: klingon"},
		{[]vm.Value{v.StrVal("a"), throwingObj(v)}, "boom"},
	} {
		for _, method := range []string{"indexOf", "lastIndexOf", "includes"} {
			_, err := v.CallMethod(buf, method, tc.args...)
			wantErr(t, err, tc.want)
		}
	}
}

func TestBufferLastIndexOfAndIncludes(t *testing.T) {
	v := setupVM()
	buf := bufFrom(t, v, "abcabc", "utf8")
	for _, tc := range []struct {
		name string
		args []vm.Value
		want float64
	}{
		{"last match", []vm.Value{v.StrVal("bc")}, 4},
		{"limited by offset", []vm.Value{v.StrVal("bc"), vm.NumVal(3)}, 1},
		{"offset at match start", []vm.Value{v.StrVal("bc"), vm.NumVal(4)}, 4},
		{"negative offset", []vm.Value{v.StrVal("a"), vm.NumVal(-4)}, 0},
		{"offset before start", []vm.Value{v.StrVal("a"), vm.NumVal(-7)}, -1},
		{"NaN searches whole buffer", []vm.Value{v.StrVal("c"), vm.NumVal(math.NaN())}, 5},
		{"offset past end clamps", []vm.Value{v.StrVal("c"), vm.NumVal(100)}, 5},
		{"needle longer than buffer", []vm.Value{v.StrVal("abcabcabc")}, -1},
		{"not found", []vm.Value{v.StrVal("zz")}, -1},
		{"empty needle", []vm.Value{v.StrVal("")}, 6},
		{"empty needle with offset", []vm.Value{v.StrVal(""), vm.NumVal(2)}, 2},
		{"empty needle before start", []vm.Value{v.StrVal(""), vm.NumVal(-100)}, -1},
		{"object offset coerces to NaN", []vm.Value{vm.NumVal('a'), arrayLike(v, vm.NumVal(0))}, 3},
	} {
		if got := mustCall(t, v, buf, "lastIndexOf", tc.args...); got.Num != tc.want {
			t.Fatalf("lastIndexOf %s = %v, want %v", tc.name, got.Num, tc.want)
		}
	}

	for _, tc := range []struct {
		args []vm.Value
		want bool
	}{
		{[]vm.Value{vm.NumVal('c')}, true},
		{[]vm.Value{v.StrVal("ab"), vm.NumVal(4)}, false},
		{[]vm.Value{v.StrVal("")}, true},
		{[]vm.Value{v.StrVal("6162"), v.StrVal("hex")}, true},
	} {
		if got := mustCall(t, v, buf, "includes", tc.args...); got.Bool != tc.want {
			t.Fatalf("includes(%v) = %v, want %v", tc.args, got.Bool, tc.want)
		}
	}
}

// ---------- mutation ----------

func TestBufferWrite(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	for _, tc := range []struct {
		name    string
		size    float64
		args    []vm.Value
		written float64
		want    string
	}{
		{"default", 4, []vm.Value{v.StrVal("ab")}, 2, "61620000"},
		{"offset", 4, []vm.Value{v.StrVal("ab"), vm.NumVal(1)}, 2, "00616200"},
		{"offset and length", 4, []vm.Value{v.StrVal("abc"), vm.NumVal(1), vm.NumVal(2)}, 2, "00616200"},
		{"length beyond space", 4, []vm.Value{v.StrVal("abcdef"), vm.NumVal(2), vm.NumVal(4)}, 2, "00006162"},
		{"offset at end", 2, []vm.Value{v.StrVal("a"), vm.NumVal(2)}, 0, "0000"},
		{"encoding as offset", 3, []vm.Value{v.StrVal("0a0b"), v.StrVal("hex")}, 2, "0a0b00"},
		{"encoding as length", 3, []vm.Value{v.StrVal("0a0b"), vm.NumVal(1), v.StrVal("hex")}, 2, "000a0b"},
		{"explicit encoding", 4, []vm.Value{v.StrVal("/w=="), vm.NumVal(0), vm.NumVal(4), v.StrVal("base64")}, 1, "ff000000"},
		{"utf8 never splits a code point", 3, []vm.Value{v.StrVal("a€")}, 1, "610000"},
		{"utf8 truncation with full rune", 5, []vm.Value{v.StrVal("€€"), vm.NumVal(1)}, 3, "00e282ac00"},
		{"utf16le cuts at the byte", 3, []vm.Value{v.StrVal("ab"), v.StrVal("utf16le")}, 3, "610062"},
		{"latin1 truncates", 2, []vm.Value{v.StrVal("abc"), v.StrVal("latin1")}, 2, "6162"},
		{"empty buffer", 0, []vm.Value{v.StrVal("a")}, 0, ""},
	} {
		buf := mustCall(t, v, ctor, "alloc", vm.NumVal(tc.size))
		n := mustCall(t, v, buf, "write", tc.args...)
		if n.Num != tc.written || hexOf(t, v, buf) != tc.want {
			t.Fatalf("write %s: wrote %v -> %s, want %v -> %s", tc.name, n.Num, hexOf(t, v, buf), tc.written, tc.want)
		}
	}

	buf := mustCall(t, v, ctor, "alloc", vm.NumVal(4))
	for _, tc := range []struct {
		args []vm.Value
		want string
	}{
		{[]vm.Value{vm.NumVal(1)}, "The \"string\" argument must be of type string. Received a number"},
		{[]vm.Value{buf}, "The \"string\" argument must be of type string. Received a Uint8Array"},
		{[]vm.Value{v.StrVal("a"), vm.NumVal(0), vm.NumVal(5)}, "The value of \"length\" is out of range. It must be >= 0 and <= 4. Received 5"},
		{[]vm.Value{v.StrVal("a"), vm.NumVal(0), vm.NumVal(1), v.StrVal("wat")}, "Unknown encoding: wat"},
		{[]vm.Value{v.StrVal("a"), vm.BoolVal(true)}, "The \"offset\" argument must be of type number. Received type boolean (true)"},
		{[]vm.Value{v.StrVal("a"), vm.NumVal(1.5)}, "The value of \"offset\" is out of range. It must be >= 0 and <= 4. Received 1.5"},
		{[]vm.Value{v.StrVal("a"), vm.NumVal(-1)}, "The value of \"offset\" is out of range. It must be >= 0"},
		{[]vm.Value{v.StrVal("a"), vm.NumVal(5)}, "The value of \"offset\" is out of range. It must be >= 0 and <= 4. Received 5"},
		{[]vm.Value{v.StrVal("a"), vm.NumVal(0), vm.NullVal()}, "The \"length\" argument must be of type number. Received null"},
		{[]vm.Value{v.StrVal("a"), vm.NumVal(0), vm.NumVal(-2)}, "The value of \"length\" is out of range."},
	} {
		_, err := v.CallMethod(buf, "write", tc.args...)
		wantErr(t, err, tc.want)
	}
}

func TestBufferFill(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	for _, tc := range []struct {
		name string
		args []vm.Value
		want string
	}{
		{"whole", []vm.Value{vm.NumVal(1)}, "0101010101"},
		{"range", []vm.Value{vm.NumVal(1), vm.NumVal(1), vm.NumVal(3)}, "0001010000"},
		{"offset only", []vm.Value{vm.NumVal(1), vm.NumVal(3)}, "0000000101"},
		{"empty range", []vm.Value{vm.NumVal(1), vm.NumVal(3), vm.NumVal(1)}, "0000000000"},
		{"encoding as offset", []vm.Value{v.StrVal("ab"), v.StrVal("hex")}, "ababababab"},
		{"encoding as end", []vm.Value{v.StrVal("abcd"), vm.NumVal(2), v.StrVal("hex")}, "0000abcdab"},
		{"explicit encoding", []vm.Value{v.StrVal("a"), vm.NumVal(0), vm.NumVal(4), v.StrVal("utf16le")}, "6100610000"},
		{"buffer pattern", []vm.Value{bufFrom(t, v, "0102", "hex"), vm.NumVal(1)}, "0001020102"},
		{"empty string zeroes", []vm.Value{v.StrVal("")}, "0000000000"},
	} {
		buf := mustCall(t, v, ctor, "alloc", vm.NumVal(5))
		ret := mustCall(t, v, buf, "fill", tc.args...)
		if ret.Obj() != buf.Obj() {
			t.Fatalf("fill %s should return this", tc.name)
		}
		if got := hexOf(t, v, buf); got != tc.want {
			t.Fatalf("fill %s = %s, want %s", tc.name, got, tc.want)
		}
	}

	buf := mustCall(t, v, ctor, "alloc", vm.NumVal(2))
	for _, args := range [][]vm.Value{
		{v.StrVal("a"), vm.NumVal(0), vm.NumVal(2), v.StrVal("zz")},
		{vm.NumVal(1), throwingObj(v)},
		{vm.NumVal(1), vm.NumVal(0), throwingObj(v)},
		{vm.NumVal(1), vm.NumVal(-2)},
		{throwingObj(v)},
	} {
		if _, err := v.CallMethod(buf, "fill", args...); err == nil {
			t.Fatalf("fill(%v) should fail", args)
		}
	}
}

func TestBufferCopy(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	for _, tc := range []struct {
		name   string
		args   func(dst vm.Value) []vm.Value
		copied float64
		want   string
	}{
		{"whole", func(d vm.Value) []vm.Value { return []vm.Value{d} }, 4, "0102030400"},
		{"target offset clipped", func(d vm.Value) []vm.Value { return []vm.Value{d, vm.NumVal(3)} }, 2, "0000000102"},
		{"source window", func(d vm.Value) []vm.Value { return []vm.Value{d, vm.NumVal(0), vm.NumVal(1), vm.NumVal(3)} }, 2, "0203000000"},
		{"last source byte", func(d vm.Value) []vm.Value { return []vm.Value{d, vm.NumVal(0), vm.NumVal(3)} }, 1, "0400000000"},
		{"empty source window", func(d vm.Value) []vm.Value { return []vm.Value{d, vm.NumVal(0), vm.NumVal(3), vm.NumVal(1)} }, 0, "0000000000"},
		{"target start at end", func(d vm.Value) []vm.Value { return []vm.Value{d, vm.NumVal(5)} }, 0, "0000000000"},
		{"uint8array target", nil, 4, "01020304"},
	} {
		src := bufFrom(t, v, "01020304", "hex")
		dst := mustCall(t, v, ctor, "alloc", vm.NumVal(5))
		var args []vm.Value
		if tc.args == nil {
			dst = v.NewBytes(make([]byte, 4), false)
			args = []vm.Value{dst}
		} else {
			args = tc.args(dst)
		}
		n := mustCall(t, v, src, "copy", args...)
		got, _ := v.Invoke(protoFn(t, v, "toString"), dst, []vm.Value{v.StrVal("hex")})
		if n.Num != tc.copied || v.Text(got.Str()) != tc.want {
			t.Fatalf("copy %s: %v -> %s, want %v -> %s", tc.name, n.Num, v.Text(got.Str()), tc.copied, tc.want)
		}
	}

	// Overlapping copies within one buffer behave like memmove.
	buf := bufFrom(t, v, "0102030405", "hex")
	if n := mustCall(t, v, buf, "copy", buf, vm.NumVal(1), vm.NumVal(0), vm.NumVal(4)); n.Num != 4 {
		t.Fatalf("overlapping copy forward = %v", n.Num)
	}
	if got := hexOf(t, v, buf); got != "0101020304" {
		t.Fatalf("overlapping copy forward = %s", got)
	}
	mustCall(t, v, buf, "copy", buf, vm.NumVal(0), vm.NumVal(1))
	if got := hexOf(t, v, buf); got != "0102030404" {
		t.Fatalf("overlapping copy backward = %s", got)
	}

	src := bufFrom(t, v, "01", "hex")
	_, err := v.CallMethod(src, "copy", vm.NumVal(0))
	wantErr(t, err, "The \"target\" argument must be an instance of Buffer or Uint8Array.")
	_, err = v.CallMethod(src, "copy", arrayLike(v, vm.NumVal(1)))
	wantErr(t, err, "Received a data object")
	_, err = v.CallMethod(src, "copy", buf, vm.NumVal(0), vm.NumVal(-1))
	wantErr(t, err, "The value of \"sourceStart\" is out of range. It must be >= 0 and <= 1. Received -1")
	for i := 1; i <= 3; i++ {
		args := []vm.Value{buf, vm.UndefVal(), vm.UndefVal(), vm.UndefVal()}
		args[i] = throwingObj(v)
		_, err := v.CallMethod(src, "copy", args...)
		wantErr(t, err, "argument must be of type number. Received an instance of Object")
	}
}

func TestBufferSwap(t *testing.T) {
	v := setupVM()
	for _, tc := range []struct {
		method, in, want string
	}{
		{"swap16", "", ""},
		{"swap16", "01020304", "02010403"},
		{"swap32", "0102030405060708", "0403020108070605"},
		{"swap64", "0102030405060708", "0807060504030201"},
	} {
		buf := bufFrom(t, v, tc.in, "hex")
		if ret := mustCall(t, v, buf, tc.method); ret.Obj() != buf.Obj() {
			t.Fatalf("%s should return this", tc.method)
		}
		if got := hexOf(t, v, buf); got != tc.want {
			t.Fatalf("%s(%s) = %s, want %s", tc.method, tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct {
		method, in, want string
	}{
		{"swap16", "010203", "Buffer size must be a multiple of 16-bits"},
		{"swap32", "010203040506", "Buffer size must be a multiple of 32-bits"},
		{"swap64", "01020304", "Buffer size must be a multiple of 64-bits"},
	} {
		_, err := v.CallMethod(bufFrom(t, v, tc.in, "hex"), tc.method)
		wantErr(t, err, tc.want)
	}
}

// ---------- numeric accessors ----------

func TestBufferNumericVariants(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	buf := mustCall(t, v, ctor, "alloc", vm.NumVal(8))

	// Lower-case aliases, default offsets, and endianness all round-trip.
	for _, tc := range []struct {
		write, read string
		val         float64
		hex         string
	}{
		{"writeUint8", "readUint8", 0xab, "ab00000000000000"},
		{"writeUint16LE", "readUint16LE", 0x0102, "0201000000000000"},
		{"writeUint16BE", "readUint16BE", 0x0102, "0102000000000000"},
		{"writeUint32LE", "readUint32LE", 0x01020304, "0403020100000000"},
		{"writeUint32BE", "readUint32BE", 0x01020304, "0102030400000000"},
		{"writeInt32BE", "readInt32BE", -2, "fffffffe00000000"},
		{"writeInt16LE", "readInt16LE", -32768, "0080000000000000"},
		{"writeDoubleLE", "readDoubleLE", math.Inf(-1), "000000000000f0ff"},
	} {
		mustCall(t, v, buf, "fill", vm.NumVal(0))
		if n := mustCall(t, v, buf, tc.write, vm.NumVal(tc.val)); n.Num <= 0 {
			t.Fatalf("%s returned %v", tc.write, n.Num)
		}
		if got := hexOf(t, v, buf); got != tc.hex {
			t.Fatalf("%s(%v) bytes = %s, want %s", tc.write, tc.val, got, tc.hex)
		}
		if got := mustCall(t, v, buf, tc.read); got.Num != tc.val {
			t.Fatalf("%s = %v, want %v", tc.read, got.Num, tc.val)
		}
	}

	// Variable-width accessors in both byte orders and signednesses.
	for _, tc := range []struct {
		write, read string
		val, width  float64
	}{
		{"writeUintLE", "readUintLE", 0xffffffffffff, 6},
		{"writeUIntLE", "readUIntLE", 1, 1},
		{"writeUintBE", "readUintBE", 0x010203, 3},
		{"writeIntBE", "readIntBE", -0x800000000000, 6},
		{"writeIntLE", "readIntLE", -1, 2},
	} {
		if n := mustCall(t, v, buf, tc.write, vm.NumVal(tc.val), vm.NumVal(2), vm.NumVal(tc.width)); n.Num != 2+tc.width {
			t.Fatalf("%s returned %v, want %v", tc.write, n.Num, 2+tc.width)
		}
		if got := mustCall(t, v, buf, tc.read, vm.NumVal(2), vm.NumVal(tc.width)); got.Num != tc.val {
			t.Fatalf("%s(%v) = %v, want %v", tc.read, tc.width, got.Num, tc.val)
		}
	}

	// Lower-case BigInt aliases.
	maxU := bigint.BigVal(v, new(big.Int).SetUint64(math.MaxUint64))
	mustCall(t, v, buf, "writeBigUint64BE", maxU)
	if got := mustCall(t, v, buf, "readBigUint64BE"); v.BigOf(got).Int().Text(10) != "18446744073709551615" {
		t.Fatalf("readBigUint64BE = %s", v.BigOf(got).Int().Text(10))
	}
	mustCall(t, v, buf, "writeBigUint64LE", bigint.BigSmall(v, 1))
	if got := mustCall(t, v, buf, "readBigUint64LE"); v.BigOf(got).Int().Text(10) != "1" {
		t.Fatalf("readBigUint64LE = %s", v.BigOf(got).Int().Text(10))
	}
}

func TestBufferNumericErrors(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("Buffer")
	buf := mustCall(t, v, ctor, "alloc", vm.NumVal(8))
	tiny := mustCall(t, v, ctor, "alloc", vm.NumVal(2))
	pow63 := bigint.BigVal(v, new(big.Int).Lsh(big.NewInt(1), 63))
	pow64 := bigint.BigVal(v, new(big.Int).Lsh(big.NewInt(1), 64))

	for _, tc := range []struct {
		name   string
		recv   vm.Value
		method string
		args   []vm.Value
		want   string
	}{
		// offsetArg
		{"offset type", buf, "readUInt8", []vm.Value{v.StrVal("0")}, "The \"offset\" argument must be of type number. Received type string ('0')"},
		{"offset NaN", buf, "readUInt8", []vm.Value{vm.NumVal(math.NaN())}, "The value of \"offset\" is out of range. It must be an integer. Received NaN"},
		{"offset fraction", buf, "readUInt16LE", []vm.Value{vm.NumVal(0.5)}, "It must be an integer. Received 0.5"},
		{"offset negative", buf, "readUInt8", []vm.Value{vm.NumVal(-1)}, "It must be >= 0 and <= 7. Received -1"},
		{"offset past end", buf, "readDoubleBE", []vm.Value{vm.NumVal(1)}, "It must be >= 0 and <= 0. Received 1"},
		{"buffer too small", tiny, "readInt32LE", nil, "Attempt to access memory outside buffer bounds"},
		{"write offset past end", buf, "writeUInt32LE", []vm.Value{vm.NumVal(1), vm.NumVal(6)}, "It must be >= 0 and <= 4. Received 6"},
		// byteLengthArg
		{"byteLength type", buf, "readIntBE", []vm.Value{vm.NumVal(0), v.StrVal("2")}, "It must be >= 1 and <= 6. Received a string"},
		{"byteLength missing", buf, "readIntBE", []vm.Value{vm.NumVal(0)}, "It must be >= 1 and <= 6. Received undefined"},
		{"byteLength zero", buf, "readUIntLE", []vm.Value{vm.NumVal(0), vm.NumVal(0)}, "It must be >= 1 and <= 6. Received 0"},
		{"byteLength fraction", buf, "readUIntLE", []vm.Value{vm.NumVal(0), vm.NumVal(1.5)}, "It must be >= 1 and <= 6. Received 1.5"},
		{"write byteLength", buf, "writeIntLE", []vm.Value{vm.NumVal(1), vm.NumVal(0), vm.NumVal(7)}, "It must be >= 1 and <= 6. Received 7"},
		// number writes: NaN and values outside the range fail
		{"int value NaN", buf, "writeInt8", []vm.Value{v.StrVal("x")}, "It must be >= -128 and <= 127. Received NaN"},
		{"int value fraction below", buf, "writeUInt16BE", []vm.Value{vm.NumVal(-0.5)}, "It must be >= 0 and <= 65535. Received -0.5"},
		{"int8 underflow", buf, "writeInt8", []vm.Value{vm.NumVal(-129)}, "It must be >= -128 and <= 127. Received -129"},
		{"uint16 negative", buf, "writeUInt16LE", []vm.Value{vm.NumVal(-1)}, "It must be >= 0 and <= 65535. Received -1"},
		{"int48 overflow", buf, "writeIntBE", []vm.Value{vm.NumVal(1 << 47), vm.NumVal(0), vm.NumVal(6)}, "It must be >= -(2 ** 47) and < 2 ** 47. Received 140737488355328"},
		// float writes
		{"float value type", buf, "writeFloatLE", []vm.Value{bigint.BigSmall(v, 1)}, "Conversion from 'BigInt' to 'number' is not allowed."},
		// BigInt writes
		{"bigint type", buf, "writeBigInt64LE", []vm.Value{vm.NumVal(1)}, "The \"value\" argument must be of type bigint. Received type number (1)"},
		{"bigint signed overflow", buf, "writeBigInt64BE", []vm.Value{pow63}, "It must be >= -(2n ** 63n) and < 2n ** 63n. Received 9_223_372_036_854_775_808n"},
		{"bigint unsigned overflow", buf, "writeBigUInt64LE", []vm.Value{pow64}, "It must be >= 0n and < 2n ** 64n. Received 18_446_744_073_709_551_616n"},
		{"bigint unsigned negative", buf, "writeBigUInt64BE", []vm.Value{bigint.BigSmall(v, -1)}, "It must be >= 0n and < 2n ** 64n. Received -1n"},
		{"bigint negative grouped", buf, "writeBigUInt64BE", []vm.Value{bigint.BigSmall(v, -(1 << 40))}, "Received -1_099_511_627_776n"},
		{"bigint offset", buf, "writeBigInt64LE", []vm.Value{bigint.BigSmall(v, 1), vm.NumVal(1)}, "It must be >= 0 and <= 0. Received 1"},
	} {
		_, err := v.CallMethod(tc.recv, tc.method, tc.args...)
		if err == nil {
			t.Fatalf("%s: expected error", tc.name)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: error %q does not contain %q", tc.name, err.Error(), tc.want)
		}
	}

	// Failed writes leave the buffer untouched.
	if got := hexOf(t, v, buf); got != "0000000000000000" {
		t.Fatalf("buffer modified by failed writes: %s", got)
	}
}

func TestBufferFillSelfOverlapAndLarge(t *testing.T) {
	// Verify self-overlapping slice fills and large doubling fills.
	v := setupVM()
	ctor := v.GetGlobal("Buffer")

	// Self-overlapping fill preserves the snapshot of the source slice.
	buf := bufFrom(t, v, "abcdef", "utf8")
	sub, err := v.CallMethod(buf, "slice", vm.NumVal(1), vm.NumVal(3))
	if err != nil {
		t.Fatalf("slice: %v", err)
	}
	if _, err := v.CallMethod(buf, "fill", sub); err != nil {
		t.Fatalf("fill(sub): %v", err)
	}
	sVal, err := v.CallMethod(buf, "toString")
	if err != nil || v.Text(sVal.Str()) != "bcbcbc" {
		t.Fatalf("self-overlapping fill = %q (%v), want %q", v.Text(sVal.Str()), err, "bcbcbc")
	}

	// Exponential doubling fill across a multi-kilobyte buffer.
	bigBuf, err := v.CallMethod(ctor, "alloc", vm.NumVal(4099), v.StrVal("ab"))
	if err != nil {
		t.Fatalf("alloc: %v", err)
	}
	bigStr, err := v.CallMethod(bigBuf, "toString")
	if err != nil {
		t.Fatalf("toString: %v", err)
	}
	got := v.Text(bigStr.Str())
	if len(got) != 4099 || got[:4] != "abab" || got[4096:] != "aba" {
		t.Fatalf("large fill len=%d prefix=%q suffix=%q", len(got), got[:4], got[4096:])
	}
}
