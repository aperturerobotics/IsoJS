package core

// Obj represents a heap-allocated object.
type Obj struct {
	// Proto is the object's prototype, or nil when it has none.
	Proto *ID
	// Kind selects the object's representation and which other fields apply.
	Kind ObjKind
	// Flags holds object flags such as NotCallback.
	Flags uint32
	// Props is the object's own property table.
	Props Props
	// Elements holds an array's elements.
	Elements []Value
	// Native holds the metadata of a native function.
	Native *NativeInfo
	// DateMs is a date's time value in milliseconds.
	DateMs float64
	// Bytes holds the backing storage and view of a bytes object.
	Bytes *BytesData
	// ListItems holds the items a list iterator walks.
	ListItems []Value
	// IterPos is the index in ListItems of the next item a list iterator returns.
	IterPos int
	// RegExpSrc is a regular expression's source pattern.
	RegExpSrc string
	// RegExpFlg is a regular expression's flags text.
	RegExpFlg string
	// URLText is a URL object's href text.
	URLText string
	// ParamsTxt is a URLSearchParams object's query text.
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
	// Copy the object, then replace each shared reference (prototype, properties,
	// elements, native info, bytes and list items) with its own copy.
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
