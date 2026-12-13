package ops

// MapData is the insertion-ordered table behind a Map or Set.
type MapData struct {
	// Entries holds the slots in insertion order, deleted ones as tombstones.
	Entries []MapEntry
	// Live is the number of entries that are not deleted.
	Live  int
	index map[MapKey]int
}

// NewMapData returns an empty table.
func NewMapData() *MapData { return &MapData{index: make(map[MapKey]int)} }

// Get returns the value stored under key.
func (m *MapData) Get(key MapKey) (Value, bool) {
	if i, ok := m.index[key]; ok {
		return m.Entries[i].Val, true
	}
	return Value{}, false
}

// Set stores val under key, keeping the position of an existing entry.
func (m *MapData) Set(key MapKey, raw, val Value) {
	// Overwrite in place when present, otherwise append a new live entry.
	if m.index == nil {
		m.index = make(map[MapKey]int)
	}
	if i, ok := m.index[key]; ok {
		m.Entries[i].Val = val
		return
	}
	m.index[key] = len(m.Entries)
	m.Entries = append(m.Entries, MapEntry{Key: key, RawKey: raw, Val: val})
	m.Live++
}

// Delete removes key, reporting whether it was present.
func (m *MapData) Delete(key MapKey) bool {
	// Forget the key and leave a tombstone where its entry was, so iteration
	// positions hold; nothing is done for a missing key.
	i, ok := m.index[key]
	if !ok {
		return false
	}
	delete(m.index, key)
	m.Entries[i] = MapEntry{Deleted: true}
	m.Live--
	return true
}

// NextEntry returns the first live entry at or after *pos and advances *pos past it.
func (m *MapData) NextEntry(pos *uint64) (Value, Value, bool) {
	for *pos < uint64(len(m.Entries)) {
		e := m.Entries[*pos]
		*pos++
		if !e.Deleted {
			return e.RawKey, e.Val, true
		}
	}
	return UndefVal(), UndefVal(), false
}
