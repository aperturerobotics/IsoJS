package collections

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkSetMethodsValidationErrors(b *testing.B) {
	m := vm.New(vm.RunHost{}, vm.Limits{}, vm.NewStrings())
	badObj := m.Alloc(vm.NewObj(m.Realm.ObjectProto, vm.ObjOrdinary))
	m.DefineHidden(badObj, m.Names.Size, vm.NumVal(-1))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := readSetLike(m, "union", vm.NullVal()); err == nil {
			b.Fatal("expected error")
		}
		if _, err := readSetLike(m, "difference", vm.ObjValue(badObj)); err == nil {
			b.Fatal("expected error")
		}
	}
}

func TestSetMethodsErrorsWave110(t *testing.T) {
	m := vm.New(vm.RunHost{}, vm.Limits{}, vm.NewStrings())
	if _, err := readSetLike(m, "union", vm.NullVal()); err == nil {
		t.Fatal("expected error for null")
	}
	badObj := m.Alloc(vm.NewObj(m.Realm.ObjectProto, vm.ObjOrdinary))
	m.DefineHidden(badObj, m.Names.Size, vm.NumVal(-1))
	if _, err := readSetLike(m, "difference", vm.ObjValue(badObj)); err == nil {
		t.Fatal("expected error for negative size")
	}
}
