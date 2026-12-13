package vmrt

// Obj is a heap-allocated JavaScript object.
type Obj struct {
	Kind      KindTag
	Proto     ID
	HasProto  bool
	Flags     uint32
	ClassName string
	JSONStamp uint32

	Props   []Property
	Items   []Value
	Entries []MapEntry
	Fn      NativeFn
	Inspect string

	// Optional promise and generator metadata.
	PromiseSt     PromiseState
	PromiseResult Value
	GenSt         GenState
	GenNextFn     func(vm *VM, mode int, sent Value) (Value, bool, *Value)
}

// IsCallable reports whether the object can be called as a function.
func (o *Obj) IsCallable() bool {
	return o.Kind == KindClosure || o.Kind == KindNative || o.Kind == KindBound
}
