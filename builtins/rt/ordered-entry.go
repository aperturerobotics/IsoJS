package rt

// OrderedEntry holds a single live or deleted slot in an OrderedMap.
type OrderedEntry struct {
	// Key is the canonical key the entry is indexed by.
	Key MapKey
	// RawKey is the original key value, returned when iterating.
	RawKey Value
	// Val is the value stored for the key.
	Val Value
	// Deleted marks a tombstone left by Delete, which iteration skips.
	Deleted bool
}
