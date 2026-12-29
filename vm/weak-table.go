package vm

import "math/bits"

// weakEntry holds one slot in a WeakTable open-addressed array.
// keyPlusOne stores Id+1 so 0 marks an empty slot while allowing Id(0).
// Neither field holds a Go pointer, so Go marks []weakEntry noscan.
type weakEntry struct {
	// val is the mapped value for the key object.
	val Value
	// keyPlusOne is uint32(key)+1 for an occupied slot, or 0 when empty.
	keyPlusOne uint32
}

// WeakTable maps live heap object Ids to Values for WeakMap, WeakSet, and
// private class members without insertion-order tracking or Go pointers.
type WeakTable struct {
	// slots is a power-of-two open-addressed table, or nil when empty.
	slots []weakEntry
	// live is the number of occupied entries in slots.
	live int
}

// weakSmallMax is the largest slot table retained across empty Delete resets.
const weakSmallMax = 64

// weakPruneKeep is the largest slot table retained in place across GC prunes
// so hot WeakMaps and private field tables avoid re-growing on every GC cycle.
const weakPruneKeep = 65536

// NewWeakTable allocates an empty WeakTable.
func NewWeakTable() *WeakTable {
	return &WeakTable{}
}

// weakSlot returns the initial probe index for id in a table of mask+1 slots.
func weakSlot(id Id, mask uint32) uint32 {
	h := uint32(id) * 0x9e3779b1
	return (h ^ h>>16) & mask
}

// Len returns the number of live entries in t.
func (t *WeakTable) Len() int {
	return t.live
}

// Get returns the value mapped to id, or undefined and false if absent.
func (t *WeakTable) Get(id Id) (Value, bool) {
	if len(t.slots) == 0 {
		return UndefValue(), false
	}
	want := uint32(id) + 1
	mask := uint32(len(t.slots) - 1)
	for i := weakSlot(id, mask); ; i = (i + 1) & mask {
		k := t.slots[i].keyPlusOne
		if k == want {
			return t.slots[i].val, true
		}
		if k == 0 {
			return UndefValue(), false
		}
	}
}

// ValPtr returns a pointer to the stored value for id, or nil if absent.
// An insert, delete, or prune may relocate slots and invalidate the pointer.
func (t *WeakTable) ValPtr(id Id) *Value {
	if len(t.slots) == 0 {
		return nil
	}
	want := uint32(id) + 1
	mask := uint32(len(t.slots) - 1)
	for i := weakSlot(id, mask); ; i = (i + 1) & mask {
		k := t.slots[i].keyPlusOne
		if k == want {
			return &t.slots[i].val
		}
		if k == 0 {
			return nil
		}
	}
}

// Has reports whether id is present in t.
func (t *WeakTable) Has(id Id) bool {
	return t.ValPtr(id) != nil
}

// Set inserts or updates id with val.
func (t *WeakTable) Set(id Id, val Value) {
	// Grow before exceeding 75% load factor so probe chains stay short while
	// keeping memory compact.
	if 4*(t.live+1) > 3*len(t.slots) {
		t.rehash(max(8, len(t.slots)*2))
	}

	// Probe for an existing entry or the first empty slot.
	want := uint32(id) + 1
	mask := uint32(len(t.slots) - 1)
	for i := weakSlot(id, mask); ; i = (i + 1) & mask {
		k := t.slots[i].keyPlusOne
		if k == want {
			t.slots[i].val = val
			return
		}
		if k == 0 {
			t.slots[i] = weakEntry{val: val, keyPlusOne: want}
			t.live++
			return
		}
	}
}

// Add inserts id with val and reports true if id was absent; otherwise it
// leaves the existing entry unchanged and reports false.
func (t *WeakTable) Add(id Id, val Value) bool {
	// Grow before exceeding 75% load factor so probe chains stay short while
	// keeping memory compact.
	if 4*(t.live+1) > 3*len(t.slots) {
		t.rehash(max(8, len(t.slots)*2))
	}

	// Probe for an existing entry or the first empty slot.
	want := uint32(id) + 1
	mask := uint32(len(t.slots) - 1)
	for i := weakSlot(id, mask); ; i = (i + 1) & mask {
		k := t.slots[i].keyPlusOne
		if k == want {
			return false
		}
		if k == 0 {
			t.slots[i] = weakEntry{val: val, keyPlusOne: want}
			t.live++
			return true
		}
	}
}

// Delete removes id from t and reports whether it was present.
func (t *WeakTable) Delete(id Id) bool {
	// Locate id in the probe chain.
	if len(t.slots) == 0 {
		return false
	}
	want := uint32(id) + 1
	mask := uint32(len(t.slots) - 1)
	for i := weakSlot(id, mask); ; i = (i + 1) & mask {
		k := t.slots[i].keyPlusOne
		if k == 0 {
			return false
		}
		if k == want {
			t.live--
			if t.live == 0 {
				t.resetEmpty()
				return true
			}
			t.removeAt(i)
			return true
		}
	}
}

// prune drops every entry whose key object live reports unreached and shrinks
// oversized sparse tables.
func (t *WeakTable) prune(live func(Id) bool) {
	// Skip empty tables immediately.
	if t.live == 0 {
		return
	}

	// Remove unreached entries with backward-shift deletion so probe chains stay
	// valid without tombstones.
	for i := 0; i < len(t.slots); {
		k := t.slots[i].keyPlusOne
		if k == 0 || live(Id(k-1)) {
			i++
			continue
		}
		t.live--
		if t.live == 0 {
			if len(t.slots) <= weakPruneKeep {
				clear(t.slots)
			} else {
				t.slots = nil
			}
			return
		}
		t.removeAt(uint32(i))
	}

	// Shrink only very large tables whose live count fell well below capacity.
	if len(t.slots) > weakPruneKeep && t.live*8 < len(t.slots) {
		need := max(8, (4*t.live+2)/3)
		size := 1 << bits.Len(uint(need-1))
		t.rehash(size)
	}
}

// removeAt removes the occupied entry at hole and shifts later entries in its
// cluster backward when doing so shortens or preserves their probe distance.
func (t *WeakTable) removeAt(hole uint32) {
	mask := uint32(len(t.slots) - 1)
	for next := (hole + 1) & mask; ; next = (next + 1) & mask {
		e := t.slots[next]
		if e.keyPlusOne == 0 {
			t.slots[hole] = weakEntry{}
			return
		}
		home := weakSlot(Id(e.keyPlusOne-1), mask)
		if (hole-home)&mask < (next-home)&mask {
			t.slots[hole] = e
			hole = next
		}
	}
}

// resetEmpty clears small slot arrays in place for reuse and drops large ones.
func (t *WeakTable) resetEmpty() {
	if len(t.slots) <= weakSmallMax {
		clear(t.slots)
		return
	}
	t.slots = nil
}

// rehash allocates a new power-of-two slot array of size and reinserts every
// occupied entry.
func (t *WeakTable) rehash(size int) {
	// Allocate the resized slot slice and reinsert every occupied entry.
	old := t.slots
	next := make([]weakEntry, size)
	mask := uint32(size - 1)
	for _, e := range old {
		if e.keyPlusOne == 0 {
			continue
		}
		i := weakSlot(Id(e.keyPlusOne-1), mask)
		for next[i].keyPlusOne != 0 {
			i = (i + 1) & mask
		}
		next[i] = e
	}
	t.slots = next
}
