package engine

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkReflectArgumentsListArray16(b *testing.B) {
	v := vm.New(vm.RunHost{}, vm.Limits{}, vm.NewStrings())
	items := v.NewItems(16)
	for i := range items {
		items[i] = vm.NumValue(float64(i))
	}
	arr := v.NewArray(items)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		list, err := argumentsList(v, arr)
		if err != nil || len(list) != 16 {
			b.Fatalf("argumentsList failed: %v %d", err, len(list))
		}
	}
}

func TestArgumentsListDenseHoleGetterArrayLike(t *testing.T) {
	v := vm.New(vm.RunHost{}, vm.Limits{}, vm.NewStrings())

	// 1. Dense array without holes.
	items := v.NewItems(3)
	items[0], items[1], items[2] = vm.NumValue(10), vm.NumValue(20), vm.NumValue(30)
	got, err := argumentsList(v, v.NewArray(items))
	if err != nil || len(got) != 3 || got[0].Num != 10 || got[1].Num != 20 || got[2].Num != 30 {
		t.Fatalf("dense mismatch: got=%v err=%v", got, err)
	}

	// 2. Dense array with hole reading from Array.prototype[1] getter.
	getterHits := 0
	getterFn := v.NewNativeFunc("get1", func(_ *vm.Vm, _ vm.Value, _ []vm.Value) vm.Res {
		getterHits++
		return vm.Ok(vm.NumValue(99))
	})
	v.DefineAccessor(v.Realm.ArrayProto, v.Atoms.Intern("1"), getterFn, vm.UndefValue())
	holeItems := v.NewItems(3)
	holeItems[0] = vm.NumValue(1)
	holeItems[1] = vm.UninitValue()
	holeItems[2] = vm.NumValue(3)
	got, err = argumentsList(v, v.NewArray(holeItems))
	if err != nil || getterHits != 1 || len(got) != 3 || got[0].Num != 1 || got[1].Num != 99 || got[2].Num != 3 {
		t.Fatalf("hole proto getter mismatch: got=%v hits=%d err=%v", got, getterHits, err)
	}

	// 3. Plain array-like object with getter.
	likeID := v.NewObject()
	v.Define(likeID, v.Names.Length, vm.NumValue(2))
	v.Define(likeID, v.Atoms.Intern("0"), vm.NumValue(7))
	v.DefineAccessor(likeID, v.Atoms.Intern("1"), getterFn, vm.UndefValue())
	got, err = argumentsList(v, vm.ObjValue(likeID))
	if err != nil || getterHits != 2 || len(got) != 2 || got[0].Num != 7 || got[1].Num != 99 {
		t.Fatalf("array-like mismatch: got=%v hits=%d err=%v", got, getterHits, err)
	}
}
