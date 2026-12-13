package core

// Obj represents a heap-allocated object.
type Obj struct {
	Proto     *ID
	Kind      ObjKind
	Flags     uint32
	Props     Props
	Elements  []Value
	Native    *NativeInfo
	DateMs    float64
	Bytes     *BytesData
	ListItems []Value
	IterPos   int
	RegExpSrc string
	RegExpFlg string
	URLText   string
	ParamsTxt string
}

// NewObj constructs a heap object with the given prototype and kind.
func NewObj(proto *ID, kind ObjKind) Obj {
	return Obj{Proto: proto, Kind: kind}
}

// IsCallable reports whether this object can be invoked as a function.
func (o *Obj) IsCallable() bool {
	return o.Kind == ObjNative || o.Kind == ObjClosure || o.Kind == ObjBound
}

// Clone returns a deep copy of the object.
func (o *Obj) Clone() Obj {
	cp := *o
	if o.Proto != nil {
		p := *o.Proto
		cp.Proto = &p
	}
	cp.Props = o.Props.Clone()
	if o.Elements != nil {
		cp.Elements = append([]Value(nil), o.Elements...)
	}
	if o.Native != nil {
		n := *o.Native
		cp.Native = &n
	}
	if o.Bytes != nil {
		b := *o.Bytes
		if o.Bytes.Data != nil {
			b.Data = append([]byte(nil), o.Bytes.Data...)
		}
		cp.Bytes = &b
	}
	if o.ListItems != nil {
		cp.ListItems = append([]Value(nil), o.ListItems...)
	}
	return cp
}
