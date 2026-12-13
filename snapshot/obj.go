package snapshot

// Obj represents a heap-allocated JS object.
type Obj struct {
	Proto     *ID
	Kind      ObjKind
	Props     map[Atom]PropSlot
	PropOrder []Atom

	// Kind-specific payloads (only the field matching Kind is populated).
	Array       []Value
	Closure     *Closure
	NativeName  string
	Map         *OrderedMap
	RegExp      *RegExpData
	DateMS      float64
	URLHref     string
	Headers     [][2]string
	TypedArr    *TypedArray
	ArrayBuf    []byte
	ErrorName   string
	ErrorMsg    string
	Bound       *BoundFunc
	Promise     *PromiseData
	Generator   *GenState
	NamespaceID string
	HostFnIdx   uint32
	BigIntHex   string
}

// NewObj constructs an Obj with an optional prototype and kind.
func NewObj(proto *ID, kind ObjKind) Obj {
	return Obj{
		Proto: proto,
		Kind:  kind,
		Props: make(map[Atom]PropSlot),
	}
}

// SetProp sets an own property on the object, maintaining insertion order.
func (o *Obj) SetProp(key Atom, slot PropSlot) {
	if o.Props == nil {
		o.Props = make(map[Atom]PropSlot)
	}
	if _, exists := o.Props[key]; !exists {
		o.PropOrder = append(o.PropOrder, key)
	}
	o.Props[key] = slot
}

// Clone returns a deep copy of Obj suitable for cloning a BootImage into a fresh VM.
func (o Obj) Clone() Obj {
	// Copy prototype reference and own property storage.
	cp := o
	if o.Proto != nil {
		p := *o.Proto
		cp.Proto = &p
	}
	if o.Props != nil {
		cp.Props = make(map[Atom]PropSlot, len(o.Props))
		for k, v := range o.Props {
			cp.Props[k] = v
		}
	}
	if o.PropOrder != nil {
		cp.PropOrder = append([]Atom(nil), o.PropOrder...)
	}

	// Copy collection and buffer payloads.
	if o.Array != nil {
		cp.Array = append([]Value(nil), o.Array...)
	}
	if o.Closure != nil {
		cl := *o.Closure
		cl.Upvals = append([]uint32(nil), o.Closure.Upvals...)
		cp.Closure = &cl
	}
	if o.Map != nil {
		cp.Map = &OrderedMap{
			Entries: append([]OrderedEntry(nil), o.Map.Entries...),
			Weak:    o.Map.Weak,
		}
	}
	if o.RegExp != nil {
		re := *o.RegExp
		cp.RegExp = &re
	}
	if o.Headers != nil {
		cp.Headers = append([][2]string(nil), o.Headers...)
	}
	if o.ArrayBuf != nil {
		cp.ArrayBuf = append([]byte(nil), o.ArrayBuf...)
	}

	// Copy typed-array, bound-function, promise, and generator payloads.
	if o.TypedArr != nil {
		ta := *o.TypedArr
		cp.TypedArr = &ta
	}
	if o.Bound != nil {
		b := *o.Bound
		b.Args = append([]Value(nil), o.Bound.Args...)
		cp.Bound = &b
	}
	if o.Promise != nil {
		pr := *o.Promise
		pr.Reactions = append([]Reaction(nil), o.Promise.Reactions...)
		if o.Promise.Thrown != nil {
			th := *o.Promise.Thrown
			pr.Thrown = &th
		}
		cp.Promise = &pr
	}
	if o.Generator != nil {
		g := *o.Generator
		cp.Generator = &g
	}
	return cp
}
