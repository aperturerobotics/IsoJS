package bigint

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkBigIntErrors(b *testing.B) {
	m := vm.NewDefault()
	Setup(m)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := BigIntOf(m, vm.UndefVal()); err == nil {
			b.Fatal("expected error")
		}
		if _, err := BigIntOf(m, m.StrVal("not-a-bigint")); err == nil {
			b.Fatal("expected error")
		}
		if _, err := bigintCall(m, vm.UndefVal(), []vm.Value{vm.NumVal(1.5)}, 0); err == nil {
			b.Fatal("expected error")
		}
		if _, err := thisBig(m, vm.UndefVal(), "toString"); err == nil {
			b.Fatal("expected error")
		}
	}
}

func TestBigIntErrorMessagesWave100(t *testing.T) {
	m := vm.NewDefault()
	Setup(m)
	if _, err := BigIntOf(m, vm.UndefVal()); err == nil {
		t.Fatal("expected error for undefined")
	}
	if _, err := bigintCall(m, vm.UndefVal(), []vm.Value{vm.NumVal(1.5)}, 0); err == nil {
		t.Fatal("expected error for non-integer")
	}
	if _, err := thisBig(m, vm.UndefVal(), "valueOf"); err == nil {
		t.Fatal("expected error for invalid receiver")
	}
}
