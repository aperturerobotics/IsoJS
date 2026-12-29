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

// accessorsDue reports whether the accessor table has grown past twice
// what the last compaction kept plus one entry per eight object slots, the
// point at which compactAccessors rebuilds it and collectDue asks for a
// collection so a run that only defines accessors still compacts.
func (h *Heap) accessorsDue() bool {
	return len(h.accs) > 2*h.accsKept+h.Len()/8
}

// compactAccessors replaces the accessor table with the entries some
// property in the heap still names, rewriting each property's index, once
// accessorsDue holds. Only a collection calls it, after its sweep or ruin,
// at a safe point where no Go frame holds a Prop or an index: every Prop
// that names an entry then sits in a slot's property list, and a dead
// slot's list is empty. Props copied by value share an index, so a remap
// table gives each old entry one new index. The walk reads every slot's
// property list once, about what the mark read for the live slots, and
// writes each accessor's index; the trigger runs it only after the table
// has grown by at least what the last compaction kept plus one entry per
// eight slots, so the table holds at most about twice its named entries
// plus that slack. The new table is fresh, so a template heap sharing the
// old one keeps it unchanged.
func (h *Heap) compactAccessors() {
	// Skip until the garbage the table may hold outweighs a heap walk.
	if !h.accessorsDue() {
		return
	}

	// Copy each named entry once, in the order the walk meets it.
	n := h.Len()
	remap := make([]uint32, len(h.accs))
	var accs []accessor
	for i := range n {
		o := h.objs.At(i)
		list := o.Props.List
		for j := range list {
			p := &list[j]
			if p.acc == 0 {
				continue
			}
			to := remap[p.acc-1]
			if to == 0 {
				accs = append(accs, h.accs[p.acc-1])
				to = uint32(len(accs))
				remap[p.acc-1] = to
			}
			if p.acc != to {
				h.ownProps(o)
				list = o.Props.List
				list[j].acc = to
			}
		}
	}
	h.accs, h.accsKept = accs, len(accs)
}
