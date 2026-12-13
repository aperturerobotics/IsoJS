package web

// Obj represents a heap-allocated object with prototype, kind, own properties, and internal data.
type Obj struct {
	Proto     ObjID
	Kind      ObjKind
	Props     []Property
	Sparse    bool
	SparseLen int

	// Typed internal slots.
	Fn      NativeFunc
	FnName  string
	FnData  Value
	Items   []Value
	Url     *UrlData
	Params  *Params
	Headers *HeaderList
	Iter    *IterData
	Map     *MapData
	Date    float64
	RegExp  *RegExpData
	Bytes   *BytesData
}
