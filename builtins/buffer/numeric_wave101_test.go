package buffer

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkNumericBitsSigned32(b *testing.B) {
	m := vm.NewDefault()
	b.ReportAllocs()
	for b.Loop() {
		u, err := numericBits(m, -123456, 4, numI)
		if err != nil || u == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkNumericBitsUnsigned16(b *testing.B) {
	m := vm.NewDefault()
	b.ReportAllocs()
	for b.Loop() {
		u, err := numericBits(m, 4096, 2, numU)
		if err != nil || u != 4096 {
			b.Fatal(err)
		}
	}
}

func TestNumericBitsRangesWave101(t *testing.T) {
	m := vm.NewDefault()
	for _, w := range []int{1, 2, 3, 4, 5, 6} {
		bits := w * 8
		maxU := float64(uint64(1)<<bits) - 1
		if _, err := numericBits(m, 0, w, numU); err != nil {
			t.Fatalf("u%d 0: %v", bits, err)
		}
		if _, err := numericBits(m, maxU, w, numU); err != nil {
			t.Fatalf("u%d max: %v", bits, err)
		}
		if _, err := numericBits(m, -1, w, numU); err == nil {
			t.Fatalf("u%d -1: expected error", bits)
		}
		half := float64(uint64(1) << (bits - 1))
		if _, err := numericBits(m, -half, w, numI); err != nil {
			t.Fatalf("i%d min: %v", bits, err)
		}
		if _, err := numericBits(m, half-1, w, numI); err != nil {
			t.Fatalf("i%d max: %v", bits, err)
		}
		if _, err := numericBits(m, half, w, numI); err == nil {
			t.Fatalf("i%d overflow: expected error", bits)
		}
	}
}
