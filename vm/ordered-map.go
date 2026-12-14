package vm

// OrderedMap preserves insertion order with O(1) lookup, insertion, and deletion.
// The zero value is an empty map ready to use.
type OrderedMap struct {
	// entries is the entries in insertion order, including deleted ones.
	// Chunked storage keeps a growing map from copying every entry.
	entries chunkList[MapEntry]
	// strs is the position in entries of each string key, by its text. String
	// keys dominate real maps, and a map keyed by string takes Go's fast
	// string hash instead of hashing the whole MapKey struct.
	strs map[string]int
	// index is the position in entries of each key of any other kind.
	index map[MapKey]int
	// Live is the number of entries that are not deleted.
	Live int
}

// NewOrderedMap allocates an empty OrderedMap.
func NewOrderedMap() *OrderedMap {
	return &OrderedMap{}
}

// find returns the position in entries of key.
func (m *OrderedMap) find(key MapKey) (int, bool) {
	if key.Kind == KindStr {
		idx, ok := m.strs[key.Big]
		return idx, ok
	}
	idx, ok := m.index[key]
	return idx, ok
}

// place records the position in entries of key.
func (m *OrderedMap) place(key MapKey, idx int) {
	if key.Kind == KindStr {
		if m.strs == nil {
			m.strs = make(map[string]int)
		}
		m.strs[key.Big] = idx
		return
	}
	if m.index == nil {
		m.index = make(map[MapKey]int)
	}
	m.index[key] = idx
}

// Get returns the value for key if present.
func (m *OrderedMap) Get(key MapKey) (Value, bool) {
	if idx, ok := m.find(key); ok {
		return m.entries.At(idx).Val, true
	}
	return UndefValue(), false
}

// Has reports whether key is present.
func (m *OrderedMap) Has(key MapKey) bool {
	_, ok := m.find(key)
	return ok
}

// Set inserts or updates key with entryKey and val.
func (m *OrderedMap) Set(key MapKey, entryKey Value, val Value) {
	// Update existing entry in place to preserve insertion order.
	if idx, ok := m.find(key); ok {
		m.entries.At(idx).Val = val
		return
	}
	m.place(key, m.entries.Push(MapEntry{MapKey: key, Key: entryKey, Val: val}))
	m.Live++
}

// Len returns the number of live entries.
func (m *OrderedMap) Len() int { return m.Live }

// NextEntry returns the first live entry at or after *pos and advances *pos
// past it. Entries appended during iteration are visited; ok is false once
// the end is reached. A cleared map restarts positions from zero, so cursors
// beyond the end simply report completion.
func (m *OrderedMap) NextEntry(pos *int) (key, val Value, ok bool) {
	for *pos < m.entries.Len() {
		e := m.entries.At(*pos)
		*pos++
		if !e.Deleted {
			return e.Key, e.Val, true
		}
	}
	return UndefValue(), UndefValue(), false
}

// Delete removes key if present, returning whether it existed.
func (m *OrderedMap) Delete(key MapKey) bool {
	// Look up the slot and drop it from the index if present.
	idx, ok := m.find(key)
	if !ok {
		return false
	}
	if key.Kind == KindStr {
		delete(m.strs, key.Big)
	} else {
		delete(m.index, key)
	}

	// Leave a tombstone so iteration cursors keep their positions.
	e := m.entries.At(idx)
	e.Deleted = true
	e.Key = UndefValue()
	e.Val = UndefValue()
	m.Live--
	return true
}

// Clear removes all entries.
func (m *OrderedMap) Clear() {
	m.entries.Reset()
	clear(m.strs)
	clear(m.index)
	m.Live = 0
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

// Compact drops deleted tombstones when they exceed half the entries.
func (m *OrderedMap) Compact() {
	// Skip compaction unless tombstones exceed half of a non-trivial table.
	n := m.entries.Len()
	if n <= 16 || m.Live*2 >= n {
		return
	}

	// Rebuild dense entries and refresh the index map.
	old := m.entries
	m.entries.Reset()
	clear(m.strs)
	clear(m.index)
	for i := range n {
		if e := old.At(i); !e.Deleted {
			m.place(e.MapKey, m.entries.Push(*e))
		}
	}
}
