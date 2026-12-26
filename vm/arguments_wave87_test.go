package vm

import "testing"

func BenchmarkArgumentsValues150(b *testing.B) {
	v := NewDefault()
	items := make([]Value, 150)
	for i := range items {
		items[i] = NumValue(float64(i))
	}
	obj := NewObj(v.Realm.ObjectProto, ObjArguments)
	obj.Items = items
	obj.Props.List = make([]Prop, 0, 2)
	obj.Props.PushNew(v.Names.Length, NumValue(float64(len(items))), PropHidden)
	obj.Props.PushNew(SymIterator, ObjValue(v.Realm.ArgumentsValues), PropHidden)
	argsVal := ObjValue(v.Alloc(obj))
	b.ReportAllocs()
	for b.Loop() {
		res := argumentsValues(v, argsVal, nil, NoID)
		if res.IsErr {
			b.Fatalf("unexpected err: %v", res)
		}
	}
}
