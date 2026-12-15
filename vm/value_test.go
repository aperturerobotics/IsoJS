package vm

import (
	"bytes"
	"math"
	"math/big"
	"testing"
)

func TestBigNumAndHelpers(t *testing.T) {
	// Small int64 fast path and *big.Int fallback.
	small := BigSmall(-42)
	if BigText(small, 10) != "-42" || BigText(small, 16) != "-2a" {
		t.Fatalf("unexpected small BigText: %s", BigText(small, 10))
	}
	if BigToF64(small) != -42 {
		t.Fatalf("unexpected BigToF64: %v", BigToF64(small))
	}
	neg, mag := BigBytes(small)
	if !neg || len(mag) != 1 || mag[0] != 42 {
		t.Fatalf("unexpected BigBytes: neg=%v mag=%v", neg, mag)
	}

	hugeInt, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
	huge := Big(hugeInt)
	if BigText(huge, 10) != "123456789012345678901234567890" {
		t.Fatalf("unexpected huge BigText: %s", BigText(huge, 10))
	}
	if huge.Cmp(small) <= 0 || small.Cmp(huge) >= 0 {
		t.Fatalf("unexpected Cmp result")
	}
	m := NewDefault()
	b := m.BigVal(huge)
	if b.Kind != KindBigInt || !SameValue(b, m.BigVal(Big(hugeInt))) {
		t.Fatalf("SameValue failed for equal BigInts")
	}
}

func TestFloat16RoundTrip(t *testing.T) {
	cases := []float64{0, -0.0, 1.0, -1.5, 65504.0, 0.00006103515625, math.Inf(1), math.Inf(-1)}
	for _, c := range cases {
		bits := Float64ToFloat16(c)
		got := Float16ToFloat64(bits)
		if c == 0 {
			if got != 0 || math.Signbit(got) != math.Signbit(c) {
				t.Fatalf("zero sign mismatch for %v: got %v (sign %v)", c, got, math.Signbit(got))
			}
			continue
		}
		if got != c {
			t.Fatalf("Float16 round-trip mismatch for %v: bits=0x%04x got=%v", c, bits, got)
		}
	}
	if !math.IsNaN(Float16ToFloat64(Float64ToFloat16(math.NaN()))) {
		t.Fatal("expected NaN round-trip")
	}
	// Overflow above 65520 rounds to +Infinity.
	if !math.IsInf(Float16ToFloat64(Float64ToFloat16(70000)), 1) {
		t.Fatal("expected +Inf on Float16 overflow")
	}
}

func TestBase64AndNumericConversions(t *testing.T) {
	src := []byte("hello world?+/=")
	enc := Base64Encode(src, false, true)
	dec, err := Base64Decode(enc, false)
	if err != nil || !bytes.Equal(dec, src) {
		t.Fatalf("standard base64 round-trip failed: %v %q", err, dec)
	}
	urlEnc := Base64Encode(src, true, false)
	urlDec, err := Base64Decode(urlEnc, true)
	if err != nil || !bytes.Equal(urlDec, src) {
		t.Fatalf("url base64 round-trip failed: %v %q", err, urlDec)
	}
	nodeDec := Base64DecodeNode(urlEnc)
	if !bytes.Equal(nodeDec, src) {
		t.Fatalf("node base64 decode failed: %q", nodeDec)
	}

	// Numeric clamping and integer conversion checks.
	if ToUint8Clamp(-5) != 0 || ToUint8Clamp(300) != 255 || ToUint8Clamp(2.5) != 2 || ToUint8Clamp(3.5) != 4 {
		t.Fatal("ToUint8Clamp round-half-to-even failed")
	}
	if ToInt32(4294967295) != -1 || ToUint32(-1) != 4294967295 {
		t.Fatal("ToInt32 / ToUint32 wrap failed")
	}
	if ParseFloatPrefix("  -3.14e2xyz") != -314 {
		t.Fatalf("ParseFloatPrefix failed: %v", ParseFloatPrefix("  -3.14e2xyz"))
	}
	if !math.IsInf(ParseFloatPrefix("Infinity"), 1) {
		t.Fatal("ParseFloatPrefix Infinity failed")
	}
}

func TestToInt32Wraps(t *testing.T) {
	// ref is the spec's modulo algorithm; the int64 fast path must agree.
	ref := func(x float64) int32 {
		if math.IsNaN(x) || math.IsInf(x, 0) || x == 0 {
			return 0
		}
		n := math.Mod(math.Trunc(x), 4294967296)
		if n < 0 {
			n += 4294967296
		}
		return int32(uint32(n))
	}
	ins := []float64{0, math.Copysign(0, -1), -0.5, 3.9, -3.9, 2147483647, 2147483648, -2147483649,
		4294967295, 4294967296, -4294967297, 1e15 + 0.5, 1e18 + 1, -1e18 - 7, 9.2e18, -9.2e18,
		9223372036854775807, -9223372036854775808, 1e19, -1e19, 1e300, math.Inf(1), math.Inf(-1), math.NaN()}
	for i := 0; i < 2000; i++ {
		ins = append(ins, math.Ldexp(float64(i*7919%1000)-500.25, i%70))
	}
	for _, in := range ins {
		if got, want := ToInt32(in), ref(in); got != want {
			t.Fatalf("ToInt32(%v) = %d, want %d", in, got, want)
		}
	}
}
