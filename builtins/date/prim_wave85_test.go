package date

import "testing"

func BenchmarkPrimErrors(b *testing.B) {
	sym := Prim{Kind: PrimSym}
	big := Prim{Kind: PrimBig, Str: "123"}
	b.ReportAllocs()
	for b.Loop() {
		_, _ = sym.Text()
		_, _ = sym.Number()
		_, _ = big.Number()
	}
}
