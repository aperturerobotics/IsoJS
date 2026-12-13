package collector

// Obj is a heap-allocated object managed by Heap and Gc.
type Obj struct {
	// Kind says what kind of object this is.
	Kind ObjKind
	// Contained reports whether the object lives inside another object's storage.
	Contained bool
	// Proto is the prototype id, or nil when there is none.
	Proto *Id
	// Props holds the object's properties.
	Props []Prop
	// Elements holds the array elements.
	Elements []Value
	// Storage holds the raw byte storage.
	Storage []byte
	// Weak holds the entries of a weak collection.
	Weak *WeakTable
	// ExtraRefs holds extra references the collector must trace.
	ExtraRefs []Ref
}

// NewObj constructs an empty object of the given kind.
func NewObj(proto *Id, kind ObjKind) Obj {
	o := Obj{Kind: kind}
	if proto != nil {
		p := *proto
		o.Proto = &p
	}
	if kind == KindWeakMap || kind == KindWeakSet {
		o.Weak = NewWeakTable()
	}
	return o
}

// CloneBase clones a boot/base object for copy-on-write heap mutation.
func (o *Obj) CloneBase() Obj {
	// Copy the scalar fields and the weak table into the clone, then copy the
	// prototype.
	cp := Obj{
		Kind:      o.Kind,
		Contained: o.Contained,
		Weak:      o.Weak.Clone(),
	}
	if o.Proto != nil {
		p := *o.Proto
		cp.Proto = &p
	}
	if len(o.Props) > 0 {
		cp.Props = append([]Prop(nil), o.Props...)
	}
	if len(o.Elements) > 0 {
		cp.Elements = append([]Value(nil), o.Elements...)
	}
	if len(o.Storage) > 0 {
		cp.Storage = append([]byte(nil), o.Storage...)
	}
	if len(o.ExtraRefs) > 0 {
		cp.ExtraRefs = append([]Ref(nil), o.ExtraRefs...)
	}
	return cp
}

// CloneBoot clones an object for boot-image caching.
func (o *Obj) CloneBoot() (Obj, error) {
	return o.CloneBase(), nil
}

// Head visits the fixed-size header references of o (prototype and extra refs).
func (o *Obj) Head(visit func(Ref)) {
	if o.Proto != nil {
		visit(ObjRef(*o.Proto))
	}
	for _, r := range o.ExtraRefs {
		visit(r)
	}
}

// BulkLen returns the number of bulk slots (properties + elements) in o.
func (o *Obj) BulkLen() int {
	return len(o.Props) + len(o.Elements)
}

// Bulk visits bulk slots [from, to) of o.
func (o *Obj) Bulk(from, to int, visit func(Ref)) {
	propLen := len(o.Props)
	if from < propLen {
		end := min(to, propLen)
		for i := from; i < end; i++ {
			p := o.Props[i]
			if p.Key != NoAtom {
				visit(AtomRef(p.Key))
			}
			visitValue(p.Val, visit)
		}
	}
	if to > propLen {
		elemStart := max(from-propLen, 0)
		elemEnd := min(to-propLen, len(o.Elements))
		for i := elemStart; i < elemEnd; i++ {
			visitValue(o.Elements[i], visit)
		}
	}
}

// Children visits all references directly held by o (head + bulk).
func (o *Obj) Children(visit func(Ref)) {
	o.Head(visit)
	o.Bulk(0, o.BulkLen(), visit)
}
