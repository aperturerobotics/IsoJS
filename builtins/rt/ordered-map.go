package rt

// OrderedMap preserves insertion order while supporting O(1) lookup, update, and deletion.
type OrderedMap struct {
	// Entries holds the entries in insertion order, including tombstones.
	Entries []OrderedEntry
	// Index maps a key to the position of its entry.
	Index map[MapKey]int
	// Live counts the entries that are not deleted.
	Live int
}

// NewOrderedMap creates an empty OrderedMap.
func NewOrderedMap() *OrderedMap {
	return &OrderedMap{Index: make(map[MapKey]int)}
}

// Get returns the value associated with k, if present.
func (m *OrderedMap) Get(k MapKey) (Value, bool) {
	if idx, ok := m.Index[k]; ok {
		return m.Entries[idx].Val, true
	}
	return UndefValue(), false
}

// Has reports whether k is present in the map.
func (m *OrderedMap) Has(k MapKey) bool {
	_, ok := m.Index[k]
	return ok
}

// Set inserts or updates the entry for k.
func (m *OrderedMap) Set(k MapKey, rawKey, val Value) {
	// Create the index on first use, then update the value of an existing key, or
	// append a new entry.
	if m.Index == nil {
		m.Index = make(map[MapKey]int)
	}
	if idx, ok := m.Index[k]; ok {
		m.Entries[idx].Val = val
		return
	}
	m.Index[k] = len(m.Entries)
	m.Entries = append(m.Entries, OrderedEntry{Key: k, RawKey: rawKey, Val: val})
	m.Live++
}

// Delete removes k from the map and reports whether it was present.
func (m *OrderedMap) Delete(k MapKey) bool {
	// Look up the key, then drop it from the index and turn its entry into a
	// tombstone.
	idx, ok := m.Index[k]
	if !ok {
		return false
	}
	delete(m.Index, k)
	m.Entries[idx].Deleted = true
	m.Entries[idx].RawKey = UndefValue()
	m.Entries[idx].Val = UndefValue()
	m.Live--
	return true
}

// Compact removes deleted tombstones when tombstones exceed live entries.
func (m *OrderedMap) Compact() {
	if len(m.Entries) <= m.Live*2 {
		return
	}
	compacted := make([]OrderedEntry, 0, m.Live)
	for _, e := range m.Entries {
		if !e.Deleted {
			m.Index[e.Key] = len(compacted)
			compacted = append(compacted, e)
		}
	}
	m.Entries = compacted
}

// LiveKeys returns all live raw keys in insertion order.
func (m *OrderedMap) LiveKeys() []Value {
	out := make([]Value, 0, m.Live)
	for _, e := range m.Entries {
		if !e.Deleted {
			out = append(out, e.RawKey)
		}
	}
	return out
}
