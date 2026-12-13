package web

// MapData stores ordered entries for Map and Set objects.
type MapData struct {
	Entries []MapEntry
}

// Set inserts or updates a key-value entry using SameValueZero equality.
func (m *MapData) Set(key, val Value) {
	for i := range m.Entries {
		if sameValueZero(m.Entries[i].Key, key) {
			m.Entries[i].Value = val
			return
		}
	}
	m.Entries = append(m.Entries, MapEntry{Key: key, Value: val})
}
