package ops

// MapEntry is one slot of a [MapData]; deleted slots stay as tombstones so
// iteration positions remain stable.
type MapEntry struct {
	// Key is the canonical key the table finds the entry by.
	Key MapKey
	// RawKey is the key as the program gave it, which iteration returns.
	RawKey Value
	// Val is the entry's value.
	Val Value
	// Deleted is set for a tombstone left by a delete.
	Deleted bool
}
