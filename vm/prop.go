package vm

// Prop stores an object's named own property. It is 48 bytes, so a
// property list holds four entries in three cache lines; the accessor halves
// live behind one pointer because few properties are accessors.
//
// Value comes first so a whole Prop copy, which moves 16 byte chunks at
// offsets 0, 16 and 32, writes each half of Value in one store; with Value
// at offset 8 a later 16 byte load of it spanned two stores and could not
// forward from them.
type Prop struct {
	// Value is the property's value, unused for an accessor.
	Value Value
	// Key is the property's atom key.
	Key Atom
	// Flags is the property's attribute flags.
	Flags PropFlags
	// acc holds the accessor halves, or nil for a data property. It is never
	// written in place: SetAccessor installs a new one, so Props copied by
	// value do not share a later change.
	acc *accessor
}

// accessor holds the two halves of an accessor property.
type accessor struct {
	// get and set are the halves; each is valid only when its has flag is set.
	get, set Value
	// hasGet and hasSet mark a present half. A present half may hold undefined.
	hasGet, hasSet bool
}

// Getter returns the accessor's getter, or nil when it has none. The caller
// must not write through the pointer.
func (p *Prop) Getter() *Value {
	if p.acc == nil || !p.acc.hasGet {
		return nil
	}
	return &p.acc.get
}

// Setter returns the accessor's setter, or nil when it has none. The caller
// must not write through the pointer.
func (p *Prop) Setter() *Value {
	if p.acc == nil || !p.acc.hasSet {
		return nil
	}
	return &p.acc.set
}

// SetAccessor makes p an accessor with the given halves, where nil means the
// half is absent, or a data property when both are nil. It allocates one
// accessor per call.
func (p *Prop) SetAccessor(get, set *Value) {
	// Two absent halves make a data property.
	if get == nil && set == nil {
		p.acc = nil
		return
	}

	// Build a fresh pair so copies of the old Prop keep their halves.
	a := &accessor{}
	if get != nil {
		a.get, a.hasGet = *get, true
	}
	if set != nil {
		a.set, a.hasSet = *set, true
	}
	p.acc = a
}
