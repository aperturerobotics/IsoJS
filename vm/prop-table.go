package vm

// PropTable stores own properties on an object with an optional index for fast lookup.
type PropTable struct {
	// List is the properties in insertion order.
	List  []Prop
	index map[Atom]int
	// Shape names the key sequence of List for inline caches, so two tables
	// with the same nonzero Shape hold the same keys in the same order. Zero
	// names nothing. PushNew, Set adding a key and Delete removing one clear
	// it; only Heap.uniqueShape and Heap.addShape, through the Vm, name a
	// sequence again. A changed value or flag keeps the sequence and Shape.
	Shape uint32
}

// Get looks up a property by Atom key.
func (pt *PropTable) Get(key Atom) (*Prop, bool) {
	if pt.index != nil {
		if idx, ok := pt.index[key]; ok {
			return &pt.List[idx], true
		}
		return nil, false
	}
	for i := range pt.List {
		if pt.List[i].Key == key {
			return &pt.List[i], true
		}
	}
	return nil, false
}

// Find returns the position in List of the property for key, or -1.
func (pt *PropTable) Find(key Atom) int {
	if pt.index != nil {
		if idx, ok := pt.index[key]; ok {
			return idx
		}
		return -1
	}
	for i := range pt.List {
		if pt.List[i].Key == key {
			return i
		}
	}
	return -1
}

// Set updates an existing property or inserts a new one with the given flags.
func (pt *PropTable) Set(key Atom, val Value, flags PropFlags) {
	if p, ok := pt.Get(key); ok {
		p.Value = val
		return
	}
	pt.PushNew(key, val, flags)
}

// propIndexMin is the longest list that has no key index: PushNew builds one
// when the list grows past it.
const propIndexMin = 8

// PushNew appends a new property without checking for duplicates.
func (pt *PropTable) PushNew(key Atom, val Value, flags PropFlags) {
	idx := len(pt.List)
	pt.Shape = 0
	pt.List = append(pt.List, Prop{Key: key, Value: val, Flags: flags})
	if pt.index != nil {
		pt.index[key] = idx
	} else if len(pt.List) > propIndexMin {
		// Size the index for the list's capacity, which ReserveProps sets
		// for a built-in's known properties, so filling it never rehashes.
		pt.index = make(map[Atom]int, cap(pt.List))
		for i, p := range pt.List {
			pt.index[p.Key] = i
		}
	}
}

// Delete removes a property by key if configurable, returning whether deletion succeeded.
func (pt *PropTable) Delete(key Atom) bool {
	// Locate the property index via the hash index or linear scan.
	idx := -1
	if pt.index != nil {
		var ok bool
		idx, ok = pt.index[key]
		if !ok {
			return true
		}
	} else {
		for i := range pt.List {
			if pt.List[i].Key == key {
				idx = i
				break
			}
		}
		if idx < 0 {
			return true
		}
	}
	if pt.List[idx].Flags&PropConfigurable == 0 {
		return false
	}
	pt.Shape = 0
	pt.List = append(pt.List[:idx], pt.List[idx+1:]...)
	if pt.index != nil {
		delete(pt.index, key)
		for i := idx; i < len(pt.List); i++ {
			pt.index[pt.List[i].Key] = i
		}
	}
	return true
}
