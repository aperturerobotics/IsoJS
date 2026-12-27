package vm

import "testing"

func BenchmarkBigIntShiftAndPowSmall(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	a := v.bigInt64(7)
	shift := v.bigInt64(10)
	exp := v.bigInt64(12)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		r1, errVal, _ := v.execBigBinary(OpShl, a, shift)
		if errVal != nil {
			b.Fatal("shl failed")
		}
		r2, errVal, _ := v.execBigBinary(OpShr, r1, shift)
		if errVal != nil {
			b.Fatal("shr failed")
		}
		_, errVal, _ = v.execBigBinary(OpPow, r2, exp)
		if errVal != nil {
			b.Fatal("pow failed")
		}
	}
}

func BenchmarkBigIntCompareNumber(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	a := v.bigInt64(123456)
	num := NumValue(123456.5)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		ord, ok, errVal := v.bigCompare(a, num)
		if !ok || errVal != nil || ord >= 0 {
			b.Fatalf("unexpected compare: ord=%d ok=%v", ord, ok)
		}
	}
}

func TestBigIntShiftPowCompareEdgeCases(t *testing.T) {
	v := New(RunHost{}, Limits{}, NewStrings())
	// Negative shifts, overflow shifts, negative base pow, large pow fallback
	check := func(op OpCode, a, b int64, want string) {
		t.Helper()
		res, errVal, _ := v.execBigBinary(op, v.bigInt64(a), v.bigInt64(b))
		if errVal != nil {
			t.Fatalf("op %v(%d, %d) errored", op, a, b)
		}
		if got := v.BigOf(res).String(); got != want {
			t.Fatalf("op %v(%d, %d) = %s, want %s", op, a, b, got, want)
		}
	}
	check(OpShl, 1, 63, "9223372036854775808")
	check(OpShl, -1, 63, "-9223372036854775808")
	check(OpShl, -1, 64, "-18446744073709551616")
	check(OpShl, -5, -1, "-3")
	check(OpShl, -5, -100, "-1")
	check(OpShl, 5, -100, "0")
	check(OpShr, -5, 1, "-3")
	check(OpShr, -5, 100, "-1")
	check(OpShr, 5, 100, "0")
	check(OpShr, 1, -63, "9223372036854775808")
	check(OpPow, 2, 62, "4611686018427387904")
	check(OpPow, 2, 63, "9223372036854775808")
	check(OpPow, -3, 3, "-27")
	check(OpPow, -1, 100, "1")
	check(OpPow, -1, 101, "-1")

	// Negative exponent must still return RangeError
	if _, errVal, _ := v.execBigBinary(OpPow, v.bigInt64(2), v.bigInt64(-1)); errVal == nil {
		t.Fatal("expected error for negative exponent")
	}
}
