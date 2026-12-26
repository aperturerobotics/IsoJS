package console

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkConsoleFormatArgsSingle(b *testing.B) {
	m := vm.NewDefault()
	args := []vm.Value{m.StrVal("hello world")}
	b.ReportAllocs()
	for b.Loop() {
		s, err := formatArgs(m, args)
		if err != nil || len(s) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkConsoleFormatArgsMulti(b *testing.B) {
	m := vm.NewDefault()
	args := []vm.Value{m.StrVal("status:"), m.StrVal("ok"), m.StrVal("code:"), m.StrVal("200")}
	b.ReportAllocs()
	for b.Loop() {
		s, err := formatArgs(m, args)
		if err != nil || len(s) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkConsolePushIndented(b *testing.B) {
	var last string
	s := &state{
		indent: "  ",
		sink:   func(_, line string) { last = line },
	}
	msg := "first line of output\nsecond line of output\nthird line of output"
	b.ReportAllocs()
	for b.Loop() {
		s.push("[info] ", msg)
		if len(last) == 0 {
			b.Fatal("empty")
		}
	}
}

func TestConsoleFormatAndPushWave106(t *testing.T) {
	m := vm.NewDefault()
	if s, err := formatArgs(m, nil); err != nil || s != "" {
		t.Fatalf("empty formatArgs = (%q, %v)", s, err)
	}
	if s, err := formatArgs(m, []vm.Value{m.StrVal("only")}); err != nil || s != "only" {
		t.Fatalf("single formatArgs = (%q, %v)", s, err)
	}
	if s, err := formatArgs(m, []vm.Value{m.StrVal("a"), m.StrVal("b")}); err != nil || s != "a b" {
		t.Fatalf("multi formatArgs = (%q, %v)", s, err)
	}
	var got string
	st := &state{indent: "  ", sink: func(_, line string) { got = line }}
	st.push("[w] ", "x\ny\u2028z")
	if want := "[w]   x\n  y\u2028  z"; got != want {
		t.Fatalf("push = %q, want %q", got, want)
	}
}

// TestPushInvalidUTF8 checks that grouped output replaces each malformed byte.
func TestPushInvalidUTF8(t *testing.T) {
	var got string
	s := state{indent: "  ", sink: func(_, line string) { got = line }}
	s.push("[w] ", "é\xff\xfe\n界\u2029\xe2\x82")
	if want := "[w]   é\ufffd\ufffd\n  界\u2029  \ufffd\ufffd"; got != want {
		t.Fatalf("push = %q, want %q", got, want)
	}
}
