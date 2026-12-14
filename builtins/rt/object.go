package rt

// Object is a heap-allocated JavaScript object.
type Object struct {
	// ID is the index of the object in the VM heap.
	ID Id
	// Proto is the heap id of the prototype, where 0 means a null prototype.
	Proto Id
	// Kind selects which of the fields below the object uses.
	Kind ObjKind
	// Flags holds the integrity and capability flags.
	Flags ObjFlags
	// Props holds the own properties in definition order.
	Props []Property
	// PropIndex maps a property key to its position in Props.
	PropIndex map[string]int
	// ArrayItems holds the elements of an array object.
	ArrayItems []Value
	// Native is the Go function that implements a native function object.
	Native NativeFn
	// NativeData is the data value a native function was created with.
	NativeData Value
	// FnName is the name of a function object.
	FnName string
	// FnLen is the length of a function object.
	FnLen int
	// IsAsync marks an async function.
	IsAsync bool
	// IsGen marks a generator function.
	IsGen bool
	// BoundThis is the this value of a bound function.
	BoundThis Value
	// BoundFn is the heap id of the function a bound function calls.
	BoundFn Id
	// BoundArgs holds the leading arguments of a bound function.
	BoundArgs []Value
	// ErrorName is the name of an error object.
	ErrorName string
	// ErrorMsg is the message of an error object.
	ErrorMsg string
	// MapData holds the entries of a Map or Set.
	MapData *OrderedMap
	// BytesData describes the ArrayBuffer, DataView, or typed array view.
	BytesData *Bytes
	// Storage holds the bytes of a storage object.
	Storage []byte
	// RegExpData holds the state of a RegExp object, owned by the regexp built-in.
	RegExpData any
	// IterTarget is the heap id of the object an iterator walks.
	IterTarget Id
	// IterPos is the position of an iterator in its target.
	IterPos int
	// IterKind selects whether an iterator yields keys, values, or entries.
	IterKind IterKind
	// PrimVal is the primitive value wrapped by a Boolean, Number, or String
	// object.
	PrimVal Value
}
