package ops

// Obj is one heap object. Kind selects which of the kind-specific fields are used.
type Obj struct {
	// Kind selects what sort of object this is.
	Kind ObjKindTag
	// Flags holds the object's state bits.
	Flags ObjFlags
	// Proto is the object's prototype, or NoID for none.
	Proto ID
	// Props holds the object's own properties.
	Props Props
	// Tag is the object's toStringTag, used when describing opaque objects.
	Tag string

	// Items holds array and arguments elements, and a list iterator's values.
	Items []Value

	// FuncName is the atom of a function's virtual name property.
	FuncName Atom
	// FuncLen is the value of a function's virtual length property.
	FuncLen int
	// Native is the Go function a KindNative calls.
	Native NativeFn
	// BoundFn is the function a KindBound calls.
	BoundFn Value
	// BoundThis is the this a KindBound calls its function with.
	BoundThis Value
	// BoundArgs are the arguments a KindBound puts before the call's own.
	BoundArgs []Value

	// GetFn is the getter of a KindAccessorPair.
	GetFn Value
	// SetFn is the setter of a KindAccessorPair.
	SetFn Value

	// MapData is the table behind a Map or Set.
	MapData *MapData

	// Bytes is the element store of a typed array.
	Bytes *BytesView

	// IterTarget is the object an array or map iterator walks.
	IterTarget ID
	// IterKind selects what a collection iterator yields.
	IterKind IterKind
	// IterPos is the position an iterator has reached in what it walks.
	IterPos uint64
	// IterStr is the string a string iterator walks.
	IterStr StrID

	// AsyncSync is the synchronous iterator an async-from-sync adapter wraps.
	AsyncSync ID
	// AsyncNext is the next method of the wrapped iterator, read once when the
	// adapter was made.
	AsyncNext Value

	// GenState is a generator's lifecycle state.
	GenState GenState
	// PromiseState is a promise's settlement state.
	PromiseState PromiseState
	// PromiseValue is the value a settled promise holds.
	PromiseValue Value

	// NsRoot is the atom of the root name of a namespace path.
	NsRoot Atom
	// NsParent is the namespace a path was reached through.
	NsParent ID
	// NsName is the atom of the key that reached a path from its parent.
	NsName Atom

	// HostHooks are a host-items object's get, set and delete functions.
	HostHooks [3]Value

	// ExoticLen is the number of indexed elements an exotic object exposes.
	ExoticLen int
}

// IsCallable reports whether o can be called.
func (o *Obj) IsCallable() bool {
	switch o.Kind {
	case KindClosure, KindNative, KindBound:
		return true
	default:
		return false
	}
}

// IsOpaqueKind reports whether o is a function, promise, generator, iterator
// or namespace path: a value that is not data.
func (o *Obj) IsOpaqueKind() bool {
	switch o.Kind {
	case KindClosure, KindNative, KindBound, KindPromise, KindGenerator,
		KindAsyncGenerator, KindIterHelper, KindArrayIter, KindMapIter,
		KindStrIter, KindListIter, KindExoticIter, KindAsyncFromSync,
		KindNamespace:
		return true
	default:
		return false
	}
}
