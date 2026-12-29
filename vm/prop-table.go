package vm

import "slices"

// PropTable stores own properties on an object with an optional index for fast lookup.
type PropTable struct {
	// List is the properties in insertion order.
	List []Prop
	// index is nil while List has at most propIndexMin entries, which Get
	// scans. It sits behind a pointer, so a table without an index, nearly
	// every object's, spends one word on it. Tables are not copied by value,
	// and Heap.clone gives each copy its own index.
	index *propIndex
	// Shape names the key sequence of List for inline caches, so two tables
	// with the same nonzero Shape hold the same keys in the same order. Zero
	// names nothing. PushNew, Set adding a key and Delete removing one clear
	// it; only Heap.uniqueShape and Heap.addShape, through the Vm, name a
	// sequence again. A changed value or flag keeps the sequence and Shape.
	Shape uint32
	// shared reports whether List and index are shared read-only with a
	// cloned template and must be copied before any mutation.
	shared bool
}

// unshare detaches List and index from a shared template before mutating them.
//
//go:noinline
func (pt *PropTable) unshare() {
	if !pt.shared {
		return
	}
	if len(pt.List) > 0 {
		cp := make([]Prop, len(pt.List))
		copy(cp, pt.List)
		pt.List = cp
	} else {
		pt.List = nil
	}
	if x := pt.index; x != nil {
		slots := make([]int32, len(x.slots))
		copy(slots, x.slots)
		pt.index = &propIndex{slots: slots, base: x.base}
	}
	pt.shared = false
}

// propIndex is an open addressing hash of a PropTable's List.
type propIndex struct {
	// slots is a power of two number of slots, at least twice len(List).
	// Each holds a property's position in List plus base plus one, or zero
	// when empty. A key's probe sequence starts at indexSlot and steps by
	// one; Delete keeps every run unbroken (see indexRemove).
	slots []int32
	// base counts the properties Delete has taken off the front of List
	// since the last reindex, so the entries behind them stay as they are.
	base int32
}

// maxIndexBase is the base past which Delete rebuilds the index, so an
// entry never overflows.
const maxIndexBase = 1 << 30

// at returns the List position that the entry in slot s names.
func (x *propIndex) at(s uint32) int { return int(x.slots[s] - x.base - 1) }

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
		slots, first := pt.index.slots, pt.index.base+1
		mask := uint32(len(slots) - 1)
		for s := indexSlot(key, mask); ; s = (s + 1) & mask {
			e := slots[s]
			if e == 0 {
				return -1
			}
			if i := int(e - first); pt.List[i].Key == key {
				return i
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
	if pt.shared {
		pt.unshare()
	}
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
	// Detach from any shared template storage before mutating.
	if pt.shared {
		pt.unshare()
	}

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
	switch {
	case pt.index != nil && 2*(n+1) <= len(pt.index.slots):
		pt.index.insert(key, n)
	case n >= propIndexMin:
		pt.reindex()
	}
}

// insert records List position pos for key in the first empty slot of
// key's probe sequence.
func (x *propIndex) insert(key Atom, pos int) {
	// Probe from key's home slot to the first empty one and fill it.
	mask := uint32(len(x.slots) - 1)
	s := indexSlot(key, mask)
	for x.slots[s] != 0 {
		s = (s + 1) & mask
	}
	x.slots[s] = int32(pos) + x.base + 1
}

// reindex rebuilds the index for List. The index is sized for the list's
// capacity, which ReserveProps sets for a built-in's known properties, so
// filling the list never rebuilds it.
func (pt *PropTable) reindex() {
	// Size the index to at least twice the list's capacity.
	size := 16
	for size < 2*max(cap(pt.List), len(pt.List)) {
		size *= 2
	}

	// Make the index on first use.
	if pt.index == nil {
		pt.index = &propIndex{}
	}
	x := pt.index

	// Empty the slots, reusing them when they are large enough, and number
	// the list from its front.
	x.base = 0
	if cap(x.slots) >= size {
		x.slots = x.slots[:size]
		clear(x.slots)
	} else {
		x.slots = make([]int32, size)
	}
	for i := range pt.List {
		x.insert(pt.List[i].Key, i)
	}
}

// Delete removes a property by key if configurable, returning whether
// deletion succeeded. An indexed table closes the gap from its nearer end,
// so a program that deletes keys oldest first or newest first pays a
// constant cost for each, and any other delete moves at most half the list.
func (pt *PropTable) Delete(key Atom) bool {
	// A missing key deletes trivially; a non-configurable one refuses.
	idx := pt.Find(key)
	if idx < 0 {
		return true
	}
	if pt.List[idx].Flags&PropConfigurable == 0 {
		return false
	}
	if pt.shared {
		pt.unshare()
	}
	pt.Shape = 0
	if pt.index == nil {
		pt.List = append(pt.List[:idx], pt.List[idx+1:]...)
		return true
	}

	// Unindex the key and renumber the shorter side's entries while List
	// still holds the keys they name, then move that side over the gap.
	x := pt.index
	pt.indexRemove(pt.indexFind(key))
	if idx >= len(pt.List)/2 {
		for i := idx + 1; i < len(pt.List); i++ {
			x.slots[pt.indexFind(pt.List[i].Key)]--
		}
		pt.List = append(pt.List[:idx], pt.List[idx+1:]...)
		return true
	}
	for i := range idx {
		x.slots[pt.indexFind(pt.List[i].Key)]++
	}
	copy(pt.List[1:idx+1], pt.List[:idx])
	pt.List = pt.List[1:]
	if x.base++; x.base >= maxIndexBase {
		pt.reindex()
	}
	return true
}

// indexFind returns the slot of key, which the index must hold.
func (pt *PropTable) indexFind(key Atom) uint32 {
	// Probe from key's home slot to the slot naming key.
	x := pt.index
	mask := uint32(len(x.slots) - 1)
	s := indexSlot(key, mask)
	for pt.List[x.at(s)].Key != key {
		s = (s + 1) & mask
	}
	return s
}

// indexRemove empties slot s by backward shift deletion: each later entry
// of the same probe run whose home slot does not lie cyclically in (s, j]
// moves into the hole, so every remaining key stays reachable from its home
// slot without crossing an empty slot.
func (pt *PropTable) indexRemove(s uint32) {
	x := pt.index
	mask := uint32(len(x.slots) - 1)
	x.slots[s] = 0
	for j := (s + 1) & mask; x.slots[j] != 0; j = (j + 1) & mask {
		home := indexSlot(pt.List[x.at(j)].Key, mask)
		if (j-home)&mask >= (j-s)&mask {
			x.slots[s], x.slots[j] = x.slots[j], 0
			s = j
		}
	}
}
