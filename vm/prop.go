package vm

// Prop stores an object's named own property. It is 48 bytes, so a
// property list holds four entries in three cache lines; the accessor halves
// live in the heap's accessor table because few properties are accessors.
// Prop holds no Go pointer, so the collector never scans a property list
// and a clone copies one with a plain memmove.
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
	// acc is one more than the index of the accessor halves in the heap's
	// table, or 0 for a data property. A table entry is never written:
	// Heap.SetAccessor appends a new one, so Props copied by value do not
	// share a later change.
	acc uint32
}

// accessor holds the two halves of an accessor property.
type accessor struct {
	// get and set are the halves; each is valid only when its has flag is set.
	get, set Value
	// hasGet and hasSet mark a present half. A present half may hold undefined.
	hasGet, hasSet bool
}

// Getter returns the getter of p, a property of an object in h, or nil when
// it has none. The caller must not write through the pointer.
func (h *Heap) Getter(p *Prop) *Value {
	if p.acc == 0 {
		return nil
	}
	a := &h.accs[p.acc-1]
	if !a.hasGet {
		return nil
	}
	return &a.get
}

// Setter returns the setter of p, a property of an object in h, or nil when
// it has none. The caller must not write through the pointer.
func (h *Heap) Setter(p *Prop) *Value {
	if p.acc == 0 {
		return nil
	}
	a := &h.accs[p.acc-1]
	if !a.hasSet {
		return nil
	}
	return &a.set
}

// SetAccessor makes p, a property of an object in h, an accessor with the
// given halves, where nil means the half is absent, or a data property when
// both are nil. It appends one entry to the accessor table per call; the
// halves are read before the append, so they may point into the table.
func (h *Heap) SetAccessor(p *Prop, get, set *Value) {
	// Two absent halves make a data property.
	if get == nil && set == nil {
		p.acc = 0
		return
	}

	// Append a fresh pair so copies of the old Prop keep their halves.
	var a accessor
	if get != nil {
		a.get, a.hasGet = *get, true
	}
	if set != nil {
		a.set, a.hasSet = *set, true
	}
	h.accs = append(h.accs, a)
	p.acc = uint32(len(h.accs))
}
