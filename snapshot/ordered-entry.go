package snapshot

// OrderedEntry is a single key-value entry in an OrderedMap.
type OrderedEntry struct {
	// Key is the entry key.
	Key Value
	// Val is the entry value.
	Val Value
}
