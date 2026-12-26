package run

import (
	"strings"
	"testing"
)

func TestGetSteppingValueStringWave80(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	ascii := vm.StrVal("hello world")
	got, err := vm.GetSteppingValue(ascii, vm.Names.Length)
	if err != nil || got.Value.Num != 11 {
		t.Fatalf("ascii length: got=%v err=%v", got, err)
	}
	idx4 := vm.Atoms.Intern("4")
	got, err = vm.GetSteppingValue(ascii, idx4)
	if err != nil || vm.Text(got.Value.Str) != "o" {
		t.Fatalf("ascii[4]: got=%v err=%v", got, err)
	}
	// Non-ASCII surrogate pair (😀 is 2 UTF-16 code units).
	uni := vm.StrVal("a😀b")
	got, err = vm.GetSteppingValue(uni, vm.Names.Length)
	if err != nil || got.Value.Num != 4 {
		t.Fatalf("uni length: got=%v err=%v", got, err)
	}
	idx3 := vm.Atoms.Intern("3")
	got, err = vm.GetSteppingValue(uni, idx3)
	if err != nil || vm.Text(got.Value.Str) != "b" {
		t.Fatalf("uni[3]: got=%v err=%v", got, err)
	}
	// Missing property on string must return undefined.
	foo := vm.Atoms.Intern("foo")
	got, err = vm.GetSteppingValue(ascii, foo)
	if err != nil || got.Value.Kind != ValUndef {
		t.Fatalf("ascii.foo: got=%v err=%v", got, err)
	}
}

func BenchmarkGetSteppingValueString(b *testing.B) {
	vm := NewVM(nil, Limits{}, nil)
	s := vm.StrVal(strings.Repeat("abcdefghij", 12)) // 120-byte ASCII string
	idx50 := vm.Atoms.Intern("50")
	missing := vm.Atoms.Intern("notAProp")
	b.ReportAllocs()
	for b.Loop() {
		_, _ = vm.GetSteppingValue(s, vm.Names.Length)
		_, _ = vm.GetSteppingValue(s, idx50)
		_, _ = vm.GetSteppingValue(s, missing)
	}
}

func BenchmarkVMObjectsErrors(b *testing.B) {
	vm := NewVM(nil, Limits{}, nil)
	foo := vm.Atoms.Intern("foo")
	b.ReportAllocs()
	for b.Loop() {
		_, _ = vm.GetSteppingValue(UndefValue(), foo)
		_, _ = vm.OpWriteComputed(NumValue(42), foo, NumValue(1), false)
	}
}
