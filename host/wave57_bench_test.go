package host

import (
	"strconv"
	"testing"
)

func BenchmarkHostHeapLiveBytes(b *testing.B) {
	vm := NewVM(nil, Limits{}, nil)
	arrID := vm.NewArray(nil)
	arr := vm.GetObj(arrID)
	for i := range 200 {
		objID := vm.NewObject()
		o := vm.GetObj(objID)
		o.Put(vm.Atoms.Intern("id"), NumValue(float64(i)), PropDefault)
		o.Put(vm.Atoms.Intern("name"), vm.NewString("item-"+strconv.Itoa(i)), PropDefault)
		arr.Elems = append(arr.Elems, ObjValue(objID))
	}
	vm.Globals[vm.Atoms.Intern("items")] = ObjValue(arrID)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if Measure(vm) == 0 {
			b.Fatal("zero")
		}
	}
}
