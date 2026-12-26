package compiler

import "testing"

func BenchmarkLocalStoreKindLookup(b *testing.B) {
	ops := []Arith{ArithAdd, ArithSub, ArithMul, ArithDiv, ArithMod, ArithBitAnd, ArithBitOr, ArithBitXor}
	b.ReportAllocs()
	for b.Loop() {
		sum := uint8(0)
		for _, op := range ops {
			if k, ok := localStoreKind(op); ok {
				sum += k
			}
		}
		if sum == 0 {
			b.Fatal("zero")
		}
	}
}

func TestLocalStoreKindWave108(t *testing.T) {
	if k, ok := localStoreKind(ArithAdd); !ok || k != LocalOpAdd {
		t.Fatalf("Add = (%d, %v)", k, ok)
	}
	if k, ok := localStoreKind(ArithDiv); !ok || k != LocalOpDiv {
		t.Fatalf("Div = (%d, %v)", k, ok)
	}
	if _, ok := localStoreKind(ArithMod); ok {
		t.Fatal("Mod should not be storable")
	}
}
