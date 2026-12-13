package run

// Obj is a heap object.
type Obj struct {
	Proto         *ID
	Kind          ObjKind
	Props         Props
	NotExtensible bool
	Closure       *Closure
	Native        *NativeData
	Pair          *AccessorPair
	ArrayItems    []Value
	GenState      GenState
	GenItems      []Value
	IterItems     []Value
	IterText      string
	IterIndex     int
	Promise       *PromiseData
	ErrFailure    *ErrorFailure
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
