package console

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkConsoleFormatPrimitives(b *testing.B) {
	m := vm.NewDefault()
	vals := []vm.Value{
		vm.NullVal(),
		vm.BoolVal(true),
		vm.BoolVal(false),
		vm.NumVal(42),
		vm.NumVal(3.14),
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, v := range vals {
			if len(Format(m, v)) == 0 {
				b.Fatal("empty")
			}
		}
	}
}

func TestConsoleFormatPrimitivesWave103(t *testing.T) {
	m := vm.NewDefault()
	if Format(m, vm.NullVal()) != "null" ||
		Format(m, vm.BoolVal(true)) != "true" ||
		Format(m, vm.BoolVal(false)) != "false" ||
		Format(m, vm.NumVal(42)) != "42" {
		t.Fatal("primitive Format mismatch")
	}
}
