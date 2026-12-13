package run

// Obj is a heap object.
type Obj struct {
	// Proto is the prototype's id, or nil when there is none.
	Proto *ID
	// Kind says which payload fields the object uses.
	Kind ObjKind
	// Props are the object's own properties.
	Props Props
	// NotExtensible is true when new properties may not be added.
	NotExtensible bool
	// Closure is the payload of a KindClosure object.
	Closure *Closure
	// Native is the payload of a KindNative object.
	Native *NativeData
	// Pair is the payload of a KindAccessorPair object.
	Pair *AccessorPair
	// ArrayItems holds the elements of an array or arguments object.
	ArrayItems []Value
	// GenState is a generator's state.
	GenState GenState
	// GenItems holds the values a generator has yet to produce.
	GenItems []Value
	// IterItems holds the values an array iterator walks.
	IterItems []Value
	// IterText is the string a string iterator walks.
	IterText string
	// IterIndex is the position of an iterator in IterItems or IterText.
	IterIndex int
	// Promise is the payload of a KindPromise object.
	Promise *PromiseData
	// ErrFailure is the structured failure of a KindError object, or nil.
	ErrFailure *ErrorFailure
	// Contained marks an object another object's property refers to.
	Contained bool
}

// NewObj returns an object of kind with prototype proto.
func NewObj(proto *ID, kind ObjKind) *Obj {
	var p *ID
	if proto != nil {
		cp := *proto
		p = &cp
	}
	return &Obj{Proto: p, Kind: kind}
}

// IsCallable reports whether the object is a function.
func (o *Obj) IsCallable() bool { return o.Kind == KindClosure || o.Kind == KindNative }
