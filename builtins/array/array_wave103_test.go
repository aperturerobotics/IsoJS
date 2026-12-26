package array

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkArrayReceiverError(b *testing.B) {
	m := vm.NewDefault()
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if i&1023 == 1023 {
			b.StopTimer()
			m = vm.NewDefault()
			b.StartTimer()
		}
		if _, err := arrId(m, vm.UndefVal(), "push"); err == nil {
			b.Fatal("expected error")
		}
	}
}

func TestArrayReceiverErrorWave103(t *testing.T) {
	m := vm.NewDefault()
	if _, err := arrId(m, vm.UndefVal(), "push"); err == nil {
		t.Fatal("expected receiver error")
	}
}
