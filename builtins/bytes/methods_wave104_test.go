package bytes

import (
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkUint8FromHex256(b *testing.B) {
	m := vm.NewDefault()
	Setup(m)
	hexStr := m.StrVal(strings.Repeat("deadbeef01234567", 16))
	args := []vm.Value{hexStr}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if i&1023 == 1023 {
			b.StopTimer()
			m = vm.NewDefault()
			Setup(m)
			hexStr = m.StrVal(strings.Repeat("deadbeef01234567", 16))
			args[0] = hexStr
			b.StartTimer()
		}
		v, err := uint8FromHex(m, vm.Undef(), args, 0)
		if err != nil || v.Kind != vm.KindObj {
			b.Fatal(err)
		}
	}
}

func TestUint8FromHexWave104(t *testing.T) {
	m := vm.NewDefault()
	Setup(m)
	v, err := uint8FromHex(m, vm.Undef(), []vm.Value{m.StrVal("48656c6C6F")}, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, ok := AsBytes(m, v)
	if !ok || string(b.Data(m)) != "Hello" {
		t.Fatalf("got %q", b.Data(m))
	}
	if _, err := uint8FromHex(m, vm.Undef(), []vm.Value{m.StrVal("zz")}, 0); err == nil {
		t.Fatal("expected error for invalid hex")
	}
}
