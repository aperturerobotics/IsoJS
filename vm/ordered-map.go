package vm

import (
	"hash/maphash"
	"math/bits"
	"slices"
)

// OrderedMap preserves insertion order with O(1) lookup, insertion, and deletion.
// The zero value is an empty map ready to use.
//
// The index is an open addressing table with linear probing over positions in
// entries. Each entry keeps its key's hash, so a set hashes the key once, finds
// the key or the free slot in one probe sequence, and growing the table
// reinserts stored hashes without rehashing any key. The table holds a slot
// for every entry pushed since it was last built, deleted or not, and stays at
// most half full; a deleted entry keeps its slot so later probes pass over it.
//
// Every entry has a position, numbered in insertion order and never reused.
// Cursors hold positions, so they stay valid across deletes, compaction and
// Clear: entries added after a Clear follow every position handed out before.
type OrderedMap struct {
	// entries is the entries in insertion order, including deleted ones.
	// Chunked storage keeps a large map from copying every entry, and
	// filling it through AppendZero keeps a small map's storage small.
	entries chunkList[MapEntry]
	// slots is the index; its length is zero or a power of two.
	slots []mapSlot
	// kept holds the positions of the first len(kept) entries, which a
	// compaction left with gaps between them. Entry i past them is at position
	// base+i. It is nil until a compaction leaves a gap.
	kept []int
	// base is the position of entry i less i, for i at or past len(kept).
	base int
	// Live is the number of entries that are not deleted.
	Live int
}

// mapSlot is one index slot: a key's hash and its position in entries plus
// one, where zero marks an empty slot.
type mapSlot struct {
	hash uint32
	pos  uint32
}

// mapSeed seeds the string key hash for the process.
var mapSeed = maphash.MakeSeed()

// hashMapKey hashes key: string text through the runtime's string hash, and
// the numeric payload through a 64 bit finalizer so that float bit patterns,
// whose low bits are often zero, spread over the low bits the table indexes by.
func hashMapKey(key MapKey) uint32 {
	// String keys carry their text in Big; hash it directly.
	if key.Kind == KindStr {
		return uint32(maphash.String(mapSeed, key.Big))
	}

	// Combine the kind, the payload and any BigInt text into one word.
	h := key.Bits ^ uint64(key.Kind)<<56
	if key.Big != "" {
		h ^= maphash.String(mapSeed, key.Big)
	}

	// Mix every input bit into the low bits with the murmur3 finalizer.
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 33
	h *= 0xc4ceb9fe1a85ec53
	h ^= h >> 33
	return uint32(h)
}

// NewOrderedMap allocates an empty OrderedMap.
func NewOrderedMap() *OrderedMap {
	return &OrderedMap{}
}

// find returns the position in entries of the live entry for key, whose hash
// is h, or else the index of the empty slot where key would go. With no table
// yet it reports slot -1.
func (m *OrderedMap) find(key MapKey, h uint32) (pos, slot int, ok bool) {
	if len(m.slots) == 0 {
		return 0, -1, false
	}
	mask := len(m.slots) - 1
	for i := int(h) & mask; ; i = (i + 1) & mask {
		s := m.slots[i]
		if s.pos == 0 {
			return 0, i, false
		}
		if s.hash == h {
			if e := m.entries.At(int(s.pos - 1)); !e.Deleted && e.matches(key) {
				return int(s.pos - 1), i, true
			}
		}
	}
}

// rebuild sizes the table for one more entry than entries holds and
// reinserts every live entry from its stored hash. It keeps the table's
// storage unless that is more than eight times what it needs.
func (m *OrderedMap) rebuild() {
	// Size the table to a power of two at least twice the entries.
	n := max(8, 2*(m.entries.Len()+1))
	size := 1 << bits.Len(uint(n-1))
	if c := cap(m.slots); size <= c && c <= 8*size {
		m.slots = m.slots[:size]
		clear(m.slots)
	} else {
		m.slots = make([]mapSlot, size)
	}

	// Reinsert live entries; deleted ones need no slot once the table is new.
	mask := size - 1
	for p := range m.entries.Len() {
		e := m.entries.At(p)
		if e.Deleted {
			continue
		}
		i := int(e.hash) & mask
		for m.slots[i].pos != 0 {
			i = (i + 1) & mask
		}
		m.slots[i] = mapSlot{hash: e.hash, pos: uint32(p + 1)}
	}
}

// Get returns the value for key if present.
func (m *OrderedMap) Get(key MapKey) (Value, bool) {
	if idx, _, ok := m.find(key, hashMapKey(key)); ok {
		return m.entries.At(idx).Val, true
	}
	return UndefValue(), false
}

// Has reports whether key is present.
func (m *OrderedMap) Has(key MapKey) bool {
	_, _, ok := m.find(key, hashMapKey(key))
	return ok
}

// Set inserts or updates key with entryKey and val. key must be the MapKey of
// entryKey, as Vm.MapKey derives it. A new entry keyed -0 stores +0, as
// Map.prototype.set and Set.prototype.add do, so iteration yields +0.
func (m *OrderedMap) Set(key MapKey, entryKey Value, val Value) {
	// Update existing entry in place to preserve insertion order.
	h := hashMapKey(key)
	idx, slot, ok := m.find(key, h)
	if ok {
		m.entries.At(idx).Val = val
		return
	}

	// Append the entry, storing a -0 key as +0.
	if entryKey.Kind == KindNum && entryKey.Num == 0 {
		entryKey.Num = 0
	}
	m.insert(slot, h, entryKey, key.Big, val)
}

// insert appends an entry for a key the map lacks, whose MapKey has hash h and
// text text, at slot, the empty one find gave.
func (m *OrderedMap) insert(slot int, h uint32, key Value, text string, val Value) {
	// Grow the table first when the new entry would fill more than half.
	if 2*(m.entries.Len()+1) > len(m.slots) {
		m.rebuild()
		mask := len(m.slots) - 1
		for slot = int(h) & mask; m.slots[slot].pos != 0; slot = (slot + 1) & mask {
		}
	}

	// Append the entry.
	pos, e := m.entries.AppendZero()
	e.Key, e.Val, e.text, e.hash = key, val, text, h
	m.slots[slot] = mapSlot{hash: h, pos: uint32(pos + 1)}
	m.Live++
}

// hashObject is hashMapKey of object id's key.
func hashObject(id Id) uint32 {
	// Mix the kind into the id, then avalanche the bits.
	h := uint64(id) ^ uint64(KindObj)<<56
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 33
	h *= 0xc4ceb9fe1a85ec53
	h ^= h >> 33
	return uint32(h)
}

// findObject is find for object id's key, comparing ids alone, so the map's
// keys must all be objects.
func (m *OrderedMap) findObject(id Id, h uint32) (e *MapEntry, slot int) {
	if len(m.slots) == 0 {
		return nil, -1
	}
	mask := len(m.slots) - 1
	for i := int(h) & mask; ; i = (i + 1) & mask {
		s := m.slots[i]
		if s.pos == 0 {
			return nil, i
		}
		if s.hash == h {
			if e := m.entries.At(int(s.pos - 1)); !e.Deleted && e.Key.Obj() == id {
				return e, i
			}
		}
	}
}

// objectVal returns where the value of object id is held, or nil when the map,
// whose keys are all objects, lacks it. An insert or a compaction moves it.
func (m *OrderedMap) objectVal(id Id) *Value {
	if e, _ := m.findObject(id, hashObject(id)); e != nil {
		return &e.Val
	}
	return nil
}

// addObject adds object obj with val and reports whether the map, whose keys
// are all objects, lacked it; it changes nothing otherwise.
func (m *OrderedMap) addObject(obj, val Value) bool {
	// The failed search gives the slot to fill.
	h := hashObject(obj.Obj())
	e, slot := m.findObject(obj.Obj(), h)
	if e != nil {
		return false
	}
	m.insert(slot, h, obj, "", val)
	return true
}

// Len returns the number of live entries.
func (m *OrderedMap) Len() int { return m.Live }

// liveIndexBefore returns how many live entries in m have a position strictly
// below pos, which is the cursor position after SaveSnapshot compacts m to its
// live entries.
func (m *OrderedMap) liveIndexBefore(pos int) int {
	count := 0
	for i := range m.entries.Len() {
		if e := m.entries.At(i); !e.Deleted && m.position(i) < pos {
			count++
		}
	}
	return count
}

// position returns the position of entry i.
func (m *OrderedMap) position(i int) int {
	if i < len(m.kept) {
		return m.kept[i]
	}
	return m.base + i
}

// seek returns the index of the first entry at or after position pos.
func (m *OrderedMap) seek(pos int) int {
	if i := pos - m.base; i >= len(m.kept) {
		return i
	}
	i, _ := slices.BinarySearch(m.kept, pos)
	return i
}

// NextEntry returns the first live entry at or after position *pos and
// advances *pos past it. Entries appended during iteration are visited; ok is
// false once the end is reached. A step costs one compare more than an index,
// or a binary search among the entries a compaction left with gaps.
func (m *OrderedMap) NextEntry(pos *int) (key, val Value, ok bool) {
	for i := m.seek(*pos); i < m.entries.Len(); i++ {
		if e := m.entries.At(i); !e.Deleted {
			*pos = m.position(i) + 1
			return e.Key, e.Val, true
		}
	}
	return UndefValue(), UndefValue(), false
}

// Delete removes key if present, returning whether it existed. It compacts
// once deleted entries outnumber live ones, so a walk or a long run of sets
// and deletes costs what the live entries do.
func (m *OrderedMap) Delete(key MapKey) bool {
	// Look up the entry.
	idx, _, ok := m.find(key, hashMapKey(key))
	if !ok {
		return false
	}

	// Leave a tombstone, whose slot stays so probes for other keys pass over
	// it, and reset immediately when the last live entry is removed so
	// oscillating small maps and sets reuse their first chunk and slot table.
	m.entries.At(idx).bury()
	m.Live--
	if m.Live == 0 {
		m.resetEmpty()
		return true
	}
	m.Compact()
	return true
}

// prune deletes every entry whose key object live reports unreached, then
// compacts. Every key must be an object, as a weak collection's are.
func (m *OrderedMap) prune(live func(Id) bool) {
	// Leave a tombstone for each dead key, as Delete does, without hashing it.
	for i := range m.entries.Len() {
		if e := m.entries.At(i); !e.Deleted && !live(e.Key.Obj()) {
			e.bury()
			m.Live--
		}
	}
	m.Compact()
}

// Clear removes all entries. Entries added later follow every position handed
// out before, so cursors go on to them.
func (m *OrderedMap) Clear() {
	m.kept, m.base = nil, m.base+m.entries.Len()
	m.entries.Reset()
	clear(m.slots)
	m.Live = 0
}

// CloneLive returns a new map holding m's live entries in insertion order.
// Each entry keeps its stored hash, so the index is built once without
// hashing any key, and the copy holds no tombstones.
func (m *OrderedMap) CloneLive() *OrderedMap {
	// Copy the live entries, then index them in one pass.
	out := &OrderedMap{Live: m.Live}
	for i := range m.entries.Len() {
		if e := m.entries.At(i); !e.Deleted {
			_, ne := out.entries.AppendZero()
			*ne = *e
		}
	}
	if out.Live > 0 {
		out.rebuild()
	}
	return out
}

// LiveKeys returns all non-deleted keys in insertion order.
func (m *OrderedMap) LiveKeys() []Value {
	out := make([]Value, 0, m.Live)
	for i := range m.entries.Len() {
		if e := m.entries.At(i); !e.Deleted {
			out = append(out, e.Key)
		}
	}
	return out
}

// LiveEntries returns all non-deleted (key, value) pairs in insertion order.
func (m *OrderedMap) LiveEntries() []MapEntry {
	out := make([]MapEntry, 0, m.Live)
	for i := range m.entries.Len() {
		if e := m.entries.At(i); !e.Deleted {
			out = append(out, *e)
		}
	}
	return out
}

// resetEmpty clears entries and slots after the last live entry disappears,
// advancing base past every handed-out position so open cursors stay valid.
func (m *OrderedMap) resetEmpty() {
	m.kept, m.base = nil, m.base+m.entries.Len()
	m.entries.truncate(0)
	if len(m.slots) <= 64 {
		clear(m.slots)
	} else {
		m.slots = nil
	}
}

// Compact drops deleted tombstones when they exceed half the entries. Each
// survivor keeps its position.
func (m *OrderedMap) Compact() {
	// Reset immediately when every entry is deleted, or skip compaction
	// unless tombstones exceed half of a non-trivial table.
	n := m.entries.Len()
	if n == 0 {
		return
	}
	if m.Live == 0 {
		m.resetEmpty()
		return
	}
	if n <= 16 || m.Live*2 >= n {
		return
	}

	// Later entries go on from the end's position. Survivors that run up to
	// it, as a queue's do, need no table of positions.
	first := 0
	for first < n && m.entries.At(first).Deleted {
		first++
	}
	base := m.base + n - m.Live
	var kept []int
	if m.position(first) != base {
		kept = make([]int, 0, m.Live)
	}

	// Move the survivors down in place, then index them.
	at := 0
	for i := first; i < n; i++ {
		e := m.entries.At(i)
		if e.Deleted {
			continue
		}
		if kept != nil {
			kept = append(kept, m.position(i))
		}
		*m.entries.At(at) = *e
		at++
	}
	m.entries.truncate(at)
	m.kept, m.base = kept, base
	m.rebuild()
}
