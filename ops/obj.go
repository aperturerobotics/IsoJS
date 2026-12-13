package ops

// Obj is one heap object. Kind selects which of the kind-specific fields are used.
type Obj struct {
	Kind  ObjKindTag
	Flags ObjFlags
	Proto ID
	Props Props
	// Tag is the object's toStringTag, used when describing opaque objects.
	Tag string

	// Items holds array and arguments elements, and a list iterator's values.
	Items []Value

	// Functions.
	FuncName  Atom
	FuncLen   int
	Native    NativeFn
	BoundFn   Value
	BoundThis Value
	BoundArgs []Value

	// Accessor pairs.
	GetFn Value
	SetFn Value

	// Maps and sets.
	MapData *MapData

	// Typed arrays.
	Bytes *BytesView

	// Iterators.
	IterTarget ID
	IterKind   IterKind
	IterPos    uint64
	IterStr    StrID

	// Async-from-sync adapters.
	AsyncSync ID
	AsyncNext Value

	// Generators and promises.
	GenState     GenState
	PromiseState PromiseState
	PromiseValue Value

	// Namespace paths.
	NsRoot   Atom
	NsParent ID
	NsName   Atom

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
