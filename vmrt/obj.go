package vmrt

// Obj is a heap-allocated JavaScript object.
type Obj struct {
	// Kind selects the object representation.
	Kind KindTag
	// Proto is the prototype object, valid when HasProto is set.
	Proto ID
	// HasProto reports whether the object has a prototype.
	HasProto bool
	// Flags holds the object flags.
	Flags uint32
	// ClassName is the class name shown for the object.
	ClassName string
	// JSONStamp is the revisit stamp that JSON serialization uses to detect
	// cycles.
	JSONStamp uint32

	// Props holds the own properties in insertion order.
	Props []Property
	// Items holds the elements of an array or list.
	Items []Value
	// Entries holds the entries of a Map or Set.
	Entries []MapEntry
	// Fn is the native body of a native function.
	Fn NativeFn
	// Inspect is the text console formatting shows in place of the object's
	// contents.
	Inspect string

	// PromiseSt is the settlement state of a promise.
	PromiseSt PromiseState
	// PromiseResult is the settled value of a promise.
	PromiseResult Value
	// GenSt is the state of a generator.
	GenSt GenState
	// GenNextFn resumes a generator with the request mode and sent value and
	// returns the yielded value, whether it finished and any thrown value.
	GenNextFn func(vm *VM, mode int, sent Value) (Value, bool, *Value)
}

// IsCallable reports whether the object can be called as a function.
func (o *Obj) IsCallable() bool {
	return o.Kind == KindClosure || o.Kind == KindNative || o.Kind == KindBound
}
