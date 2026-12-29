package vm

import "testing"

func BenchmarkVMPrivateErrors(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	nameObj := v.Alloc(Obj{Proto: NoID, Kind: ObjWeakMap, Payload: NewWeakTable()})
	v.defineOwn(nameObj, v.Names.Name, v.StrVal("#secret"), 0)
	nameVal := ObjValue(nameObj)
	otherObj := ObjValue(v.NewObject())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = v.addPrivate(NumValue(1), nameVal, NumValue(2))
		_ = v.getPrivate(otherObj, nameVal)
		_ = v.setPrivate(otherObj, nameVal, NumValue(3))
	}
}
