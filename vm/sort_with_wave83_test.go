package vm

import "testing"

func BenchmarkMergeSortBySmall16(b *testing.B) {
	src := make([]Value, 16)
	for i := range src {
		src[i] = NumVal(float64(16 - i))
	}
	vals := make([]Value, 16)
	noop := func() {}
	greater := func(l, r *Value) (bool, error) { return l.Num > r.Num, nil }
	b.ReportAllocs()
	for b.Loop() {
		copy(vals, src)
		if err := mergeSortBy(vals, noop, greater); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMergeSortBySingle(b *testing.B) {
	vals := []Value{NumVal(42)}
	noop := func() {}
	greater := func(l, r *Value) (bool, error) { return l.Num > r.Num, nil }
	b.ReportAllocs()
	for b.Loop() {
		if err := mergeSortBy(vals, noop, greater); err != nil {
			b.Fatal(err)
		}
	}
}
