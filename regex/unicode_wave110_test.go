package regex

import "testing"

func BenchmarkFoldAndUppercase(b *testing.B) {
	cps := []uint32{'a', 'Z', 'M', '0', '_', 0x00C9, 0x00E9, 0x017F, 0x03A3, 0x212A, 0x10400}
	b.ReportAllocs()
	var sink uint32
	for i := 0; i < b.N; i++ {
		for _, cp := range cps {
			sink += fold(cp) + uppercase(cp)
		}
	}
	if sink == 0 {
		b.Fatal("unexpected")
	}
}

func BenchmarkUnfoldThrough(b *testing.B) {
	cps := []uint32{'a', 'k', 's', 'Z', 0x00E9, 0x03C3}
	b.ReportAllocs()
	var sink int
	for i := 0; i < b.N; i++ {
		for _, cp := range cps {
			sink += len(unfoldThrough(folds, cp))
		}
	}
	if sink == 0 {
		b.Fatal("unexpected")
	}
}

func BenchmarkAddIcaseCodePoints(b *testing.B) {
	base := cpSetFromPairs([]uint32{'A', 'Z', 0x00C0, 0x00DE, 0x0410, 0x042F})
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		out := addIcaseCodePoints(base)
		if len(out.ivs) == 0 {
			b.Fatal("unexpected")
		}
	}
}

func TestUnicodeFoldWave110Equivalence(t *testing.T) {
	for cp := uint32(0); cp < 0x100; cp++ {
		if got, want := fold(cp), mapThrough(folds, cp); got != want {
			t.Fatalf("fold(0x%X) = 0x%X, want 0x%X", cp, got, want)
		}
		if got, want := uppercase(cp), mapThrough(toUppercase, cp); got != want {
			t.Fatalf("uppercase(0x%X) = 0x%X, want 0x%X", cp, got, want)
		}
	}
	// Verify Kelvin sign / long s / sigma unfold classes.
	for _, tc := range []struct {
		cp   uint32
		want []uint32
	}{
		{'k', []uint32{'K', 'k', 0x212A}},
		{'s', []uint32{'S', 's', 0x017F}},
		{0x03C3, []uint32{0x03A3, 0x03C2, 0x03C3}},
	} {
		got := unfoldThrough(folds, tc.cp)
		if len(got) != len(tc.want) {
			t.Fatalf("unfoldThrough(0x%X) = %v, want %v", tc.cp, got, tc.want)
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Fatalf("unfoldThrough(0x%X) = %v, want %v", tc.cp, got, tc.want)
			}
		}
	}
}
