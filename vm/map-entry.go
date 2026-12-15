package vm

// MapEntry stores a single entry inside an OrderedMap.
type MapEntry struct {
	// MapKey is the hashable form of Key used to find the entry.
	MapKey MapKey
	// Key is the entry's key.
	Key Value
	// Val is the entry's value.
	Val Value
	// Deleted marks an entry that was removed but still holds its slot.
	Deleted bool
	// hash is MapKey's hash, kept so the owning OrderedMap grows its index
	// without rehashing keys.
	hash uint32
}
