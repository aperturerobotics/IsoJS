package web

import (
	"testing"

	jsbytes "github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkCryptoRandomUUID(b *testing.B) {
	m := vm.NewDefault()
	Setup(m)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if i&1023 == 1023 {
			b.StopTimer()
			m = vm.NewDefault()
			Setup(m)
			b.StartTimer()
		}
		v, err := cryptoRandomUUID(m, vm.Undef(), nil, 0)
		if err != nil || v.Kind != vm.KindStr {
			b.Fatal(err)
		}
	}
}

func BenchmarkCryptoGetRandomValues4K(b *testing.B) {
	m := vm.NewDefault()
	jsbytes.Setup(m)
	Setup(m)
	arr := jsbytes.NewBytes(m, make([]byte, 4096), false)
	args := []vm.Value{arr}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := cryptoGetRandomValues(m, vm.Undef(), args, 0); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStructuredClonePrimitive(b *testing.B) {
	m := vm.NewDefault()
	args := []vm.Value{vm.NumVal(42)}
	b.ReportAllocs()
	for b.Loop() {
		v, err := structuredClone(m, vm.Undef(), args, 0)
		if err != nil || v.Num != 42 {
			b.Fatal(err)
		}
	}
}

func TestCryptoAndStructuredCloneWave104(t *testing.T) {
	m := vm.NewDefault()
	jsbytes.Setup(m)
	Setup(m)

	u, err := cryptoRandomUUID(m, vm.Undef(), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := m.Text(u.Str())
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[14] != '4' || s[18] != '-' || s[23] != '-' {
		t.Fatalf("bad uuid: %q", s)
	}

	arr := jsbytes.NewBytes(m, make([]byte, 32), false)
	if _, err := cryptoGetRandomValues(m, vm.Undef(), []vm.Value{arr}, 0); err != nil {
		t.Fatal(err)
	}

	got, err := structuredClone(m, vm.Undef(), []vm.Value{vm.NumVal(123)}, 0)
	if err != nil || got.Num != 123 {
		t.Fatalf("primitive clone = (%v, %v)", got, err)
	}
	if _, err := structuredClone(m, vm.Undef(), []vm.Value{vm.Value{Kind: vm.KindSym}}, 0); err == nil {
		t.Fatal("expected DataCloneError for symbol")
	}
}
