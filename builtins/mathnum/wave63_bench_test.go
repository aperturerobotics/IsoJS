package builtins

import (
	"math"
	"math/big"
	"testing"
)

func BenchmarkBigToFloat64(b *testing.B) {
	vals := []*big.Int{
		big.NewInt(0),
		big.NewInt(42),
		big.NewInt(-123456789012345),
		new(big.Int).Lsh(big.NewInt(1), 62),
		new(big.Int).Lsh(big.NewInt(1), 100),
		new(big.Int).Lsh(big.NewInt(1), 1025),
	}
	b.ReportAllocs()
	b.ResetTimer()
	var sink float64
	for i := 0; i < b.N; i++ {
		for _, v := range vals {
			sink = BigToFloat64(v)
		}
	}
	_ = sink
}

func TestBigToFloat64Equivalence(t *testing.T) {
	huge := new(big.Int).Lsh(big.NewInt(1), 1024)
	negHuge := new(big.Int).Neg(huge)
	tie := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 54), big.NewInt(1))
	tieEven := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 54), big.NewInt(3))
	cases := []*big.Int{
		nil,
		big.NewInt(0),
		big.NewInt(1),
		big.NewInt(-1),
		big.NewInt(math.MaxInt64),
		big.NewInt(math.MinInt64),
		tie,
		tieEven,
		new(big.Int).Lsh(big.NewInt(1), 128),
		new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 128)),
		huge,
		negHuge,
	}
	for _, v := range cases {
		got := BigToFloat64(v)
		var want float64
		if v != nil {
			want, _ = new(big.Float).SetInt(v).Float64()
		}
		if math.Float64bits(got) != math.Float64bits(want) {
			t.Fatalf("BigToFloat64(%v) = %v (%x), want %v (%x)", v, got, math.Float64bits(got), want, math.Float64bits(want))
		}
	}
}
