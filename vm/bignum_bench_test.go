package vm

import (
	"math/big"
	"testing"
)

func BenchmarkParseBigSmall(b *testing.B) {
	inputs := []string{"1234567890123", "-9876543210", "0xdeadbeef", "0b10101100"}
	b.ReportAllocs()
	for b.Loop() {
		for _, in := range inputs {
			if _, ok := ParseBig(in); !ok {
				b.Fatalf("ParseBig(%q) failed", in)
			}
		}
	}
}

func BenchmarkBigNumLow64Large(b *testing.B) {
	bi, _ := new(big.Int).SetString("-123456789012345678901234567890", 10)
	n := Big(bi)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if n.Low64() == 0 {
			b.Fatal("unexpected zero")
		}
	}
}

func TestBigNumLow64AndBigBytesEquivalence(t *testing.T) {
	// Test Low64 against Euclidean Mod(x, 2^64) for positive, negative, and exact multiples of 2^64
	mask := new(big.Int).Lsh(big.NewInt(1), 64)
	cases := []string{
		"0", "1", "-1",
		"18446744073709551616",       // 2^64
		"-18446744073709551616",      // -2^64
		"-18446744073709551617",      // -(2^64 + 1)
		"-1234567890123456789012345", // large negative
		"1234567890123456789012345",  // large positive
	}
	for _, s := range cases {
		bi, ok := new(big.Int).SetString(s, 10)
		if !ok {
			t.Fatal(s)
		}
		n, ok := ParseBig(s)
		if !ok {
			t.Fatalf("ParseBig(%q) failed", s)
		}
		wantLow := new(big.Int).Mod(bi, mask).Uint64()
		if got := n.Low64(); got != wantLow {
			t.Fatalf("Low64(%s) = %#x, want %#x", s, got, wantLow)
		}
		gotNeg, gotMag := BigBytes(n)
		wantNeg := bi.Sign() < 0
		wantMag := new(big.Int).Abs(bi).Bytes()
		if gotNeg != wantNeg || string(gotMag) != string(wantMag) {
			t.Fatalf("BigBytes(%s) = (%v, %x), want (%v, %x)", s, gotNeg, gotMag, wantNeg, wantMag)
		}
	}
	// MinInt64 edge case
	min64 := BigSmall(-1 << 63)
	neg, mag := BigBytes(min64)
	if !neg || len(mag) != 8 || mag[0] != 0x80 || mag[7] != 0 {
		t.Fatalf("BigBytes(MinInt64) = (%v, %x)", neg, mag)
	}
}
