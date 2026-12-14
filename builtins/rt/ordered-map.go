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
