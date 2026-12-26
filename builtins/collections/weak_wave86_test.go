package collections

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkWeakMapGetHas(b *testing.B) {
	m := vm.NewDefault()
	wmp := m.Plain(m.Realm.ObjectProto)
	tbl := &vm.OrderedMap{}
	wm := vm.ObjVal(m.Alloc(vm.Obj{Proto: wmp, Kind: vm.ObjWeakMap, Payload: tbl}))
	keys := make([]vm.Value, 16)
	for i := range keys {
		keys[i] = vm.ObjVal(m.Plain(m.Realm.ObjectProto))
		tbl.Set(m.MapKey(keys[i]), keys[i], vm.NumVal(float64(i)))
	}
	var args [1]vm.Value
	b.ReportAllocs()
	for b.Loop() {
		for _, k := range keys {
			args[0] = k
			_, _ = weakGet(m, wm, args[:], 0)
			_, _ = weakHas(m, wm, args[:], 0)
		}
	}
}
