package run

import "testing"

func BenchmarkRunClassShown(b *testing.B) {
	vm := NewVM(nil, Limits{}, nil)
	baseCtor := newClassCtor(vm, "BaseWidget", ClassBase)
	vm.Push(ObjValue(baseCtor))
	if err := vm.ClassOp(false); err != nil {
		b.Fatal(err)
	}
	vm.Pop()
	vm.Pop()

	derivedCtor := newClassCtor(vm, "ButtonWidget", ClassDerived)
	vm.Push(ObjValue(baseCtor))
	vm.Push(ObjValue(derivedCtor))
	if err := vm.ClassOp(true); err != nil {
		b.Fatal(err)
	}
	vm.Pop()
	vm.Pop()

	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = vm.ClassShown(baseCtor)
		sink = vm.ClassShown(derivedCtor)
	}
	_ = sink
}

func TestRunClassShownWave64(t *testing.T) {
	vm := NewVM(nil, Limits{}, nil)
	baseCtor := newClassCtor(vm, "BaseWidget", ClassBase)
	vm.Push(ObjValue(baseCtor))
	if err := vm.ClassOp(false); err != nil {
		t.Fatal(err)
	}
	vm.Pop()
	vm.Pop()
	if got := vm.ClassShown(baseCtor); got != "[class BaseWidget]" {
		t.Fatalf("ClassShown(base) = %q", got)
	}
	derivedCtor := newClassCtor(vm, "ButtonWidget", ClassDerived)
	vm.Push(ObjValue(baseCtor))
	vm.Push(ObjValue(derivedCtor))
	if err := vm.ClassOp(true); err != nil {
		t.Fatal(err)
	}
	vm.Pop()
	vm.Pop()
	if got := vm.ClassShown(derivedCtor); got != "[class ButtonWidget extends BaseWidget]" {
		t.Fatalf("ClassShown(derived) = %q", got)
	}
}
