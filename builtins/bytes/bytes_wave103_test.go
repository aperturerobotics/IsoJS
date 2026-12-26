package bytes

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkInspectBuffer128(b *testing.B) {
	m := vm.NewDefault()
	Setup(m)
	raw := make([]byte, 128)
	for i := range raw {
		raw[i] = byte(i * 3)
	}
	val := NewBytes(m, raw, true)
	id := val.Obj()
	b.ReportAllocs()
	for b.Loop() {
		s := Inspect(m, id)
		if len(s) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkInspectArrayBufferAndDataView(b *testing.B) {
	m := vm.NewDefault()
	Setup(m)
	ab := NewTyped(m, make([]byte, 64), ElemArrayBuffer)
	abID := ab.Obj()
	b.ReportAllocs()
	for b.Loop() {
		s := Inspect(m, abID)
		if len(s) == 0 {
			b.Fatal("empty")
		}
	}
}

func TestInspectFormatsWave103(t *testing.T) {
	m := vm.NewDefault()
	Setup(m)
	ab := NewTyped(m, make([]byte, 16), ElemArrayBuffer)
	if got, want := Inspect(m, ab.Obj()), "ArrayBuffer { byteLength: 16 }"; got != want {
		t.Fatalf("ArrayBuffer = %q, want %q", got, want)
	}
	raw := make([]byte, 52)
	for i := range raw {
		raw[i] = byte(i)
	}
	buf := NewBytes(m, raw, true)
	got := Inspect(m, buf.Obj())
	if len(got) < 20 || got[:14] != "<Buffer 00 01 " || got[len(got)-17:] != "... 2 more bytes>" {
		t.Fatalf("Buffer inspect = %q", got)
	}
}
