package vm

import "slices"

// PropTable stores own properties on an object with an optional index for fast lookup.
type PropTable struct {
	// List is the properties in insertion order.
	List []Prop
	// index is nil while List has at most propIndexMin entries, which Get
	// scans. Past that it is an open addressing hash of List: a power of two
	// number of slots, at least twice len(List), each holding a position in
	// List plus one, or zero for an empty slot. A key's probe sequence starts
	// at indexSlot and steps by one; Delete keeps every run unbroken (see
	// indexRemove). The slots sit behind a pointer, so a table without
	// an index, nearly every object's, spends one word on it instead of a
	// slice's three; each Obj is 16 bytes smaller. Tables are not copied by
	// value, and Heap.clone gives each copy its own slots.
	index *[]int32
	// Shape names the key sequence of List for inline caches, so two tables
	// with the same nonzero Shape hold the same keys in the same order. Zero
	// names nothing. PushNew, Set adding a key and Delete removing one clear
	// it; only Heap.uniqueShape and Heap.addShape, through the Vm, name a
	// sequence again. A changed value or flag keeps the sequence and Shape.
	Shape uint32
}

// indexSlot is key's first probe slot in an index of mask+1 slots. Atoms
// are dense small integers, so a multiplicative hash spreads neighbors.
func indexSlot(key Atom, mask uint32) uint32 {
	h := uint32(key) * 0x9e3779b1
	return (h ^ h>>16) & mask
}

// Get looks up a property by Atom key.
func (pt *PropTable) Get(key Atom) (*Prop, bool) {
	if i := pt.Find(key); i >= 0 {
		return &pt.List[i], true
	}
	return nil, false
}

// Find returns the position in List of the property for key, or -1.
func (pt *PropTable) Find(key Atom) int {
	if pt.index != nil {
		// Probe until key's entry or an empty slot; the index is never full.
		index := *pt.index
		mask := uint32(len(index) - 1)
		for s := indexSlot(key, mask); ; s = (s + 1) & mask {
			e := index[s]
			if e == 0 {
				return -1
			}
			if pt.List[e-1].Key == key {
				return int(e - 1)
			}
		}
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

// PushNew appends a new property without checking for duplicates. It
// writes the property's fields in place in the list's spare room: appending
// a whole Prop copies it through a bulk write barrier, since acc is a
// pointer, and assigns the list's pointer, while reslicing in place stores
// only the length and the other fields hold no pointers. acc is cleared only
// when a slot past the length still holds one from a removed property.
func (pt *PropTable) PushNew(key Atom, val Value, flags PropFlags) {
	// Extend the list in place, growing it only when full.
	pt.Shape = 0
	n := len(pt.List)
	if n == cap(pt.List) {
		pt.List = slices.Grow(pt.List, 1)
	}
	pt.List = pt.List[:n+1]

	// Fill the new slot, clearing a stale accessor.
	p := &pt.List[n]
	p.Value, p.Key, p.Flags, p.acc = val, key, flags, 0

	// Index the key once the list is long enough to need it.
	n++
	switch {
	case pt.index != nil && 2*n <= len(*pt.index):
		pt.indexInsert(key, int32(n))
	case n > propIndexMin:
		pt.reindex()
	}
}

// indexInsert records List position pos-1 for key in the first empty slot
// of key's probe sequence.
func (pt *PropTable) indexInsert(key Atom, pos int32) {
	// Probe from key's home slot to the first empty one and fill it.
	index := *pt.index
	mask := uint32(len(index) - 1)
	s := indexSlot(key, mask)
	for index[s] != 0 {
		s = (s + 1) & mask
	}
	index[s] = pos
}

// reindex rebuilds the index for List. The index is sized for the list's
// capacity, which ReserveProps sets for a built-in's known properties, so
// filling the list never rebuilds it.
func (pt *PropTable) reindex() {
	size := 16
	for size < 2*max(cap(pt.List), len(pt.List)) {
		size *= 2
	}
	switch {
	case pt.index == nil:
		index := make([]int32, size)
		pt.index = &index
	case cap(*pt.index) >= size:
		*pt.index = (*pt.index)[:size]
		clear(*pt.index)
	default:
		*pt.index = make([]int32, size)
	}
	for i := range pt.List {
		pt.indexInsert(pt.List[i].Key, int32(i+1))
	}
}

// Delete removes a property by key if configurable, returning whether deletion succeeded.
func (pt *PropTable) Delete(key Atom) bool {
	// A missing key deletes trivially; a non-configurable one refuses.
	idx := pt.Find(key)
	if idx < 0 {
		return true
	}
	if pt.List[idx].Flags&PropConfigurable == 0 {
		return false
	}
	pt.Shape = 0
	if pt.index != nil {
		// Unindex the key, then move each later property's entry down one
		// position, while List still holds the keys the entries name.
		pt.indexRemove(pt.indexFind(key))
		for i := idx + 1; i < len(pt.List); i++ {
			(*pt.index)[pt.indexFind(pt.List[i].Key)]--
		}
	}
	pt.List = append(pt.List[:idx], pt.List[idx+1:]...)
	return true
}

// indexFind returns the slot of key, which the index must hold.
func (pt *PropTable) indexFind(key Atom) uint32 {
	// Probe from key's home slot to the slot naming key.
	index := *pt.index
	mask := uint32(len(index) - 1)
	s := indexSlot(key, mask)
	for pt.List[index[s]-1].Key != key {
		s = (s + 1) & mask
	}
	return s
}

// indexRemove empties slot s by backward shift deletion: each later entry
// of the same probe run whose home slot does not lie cyclically in (s, j]
// moves into the hole, so every remaining key stays reachable from its home
// slot without crossing an empty slot.
func (pt *PropTable) indexRemove(s uint32) {
	index := *pt.index
	mask := uint32(len(index) - 1)
	index[s] = 0
	for j := (s + 1) & mask; index[j] != 0; j = (j + 1) & mask {
		home := indexSlot(pt.List[index[j]-1].Key, mask)
		if (j-home)&mask >= (j-s)&mask {
			index[s], index[j] = index[j], 0
			s = j
		}
	}
}
