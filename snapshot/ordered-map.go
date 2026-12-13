package snapshot

// OrderedMap preserves insertion order for JS Map/Set/WeakMap/WeakSet objects.
type OrderedMap struct {
	// Entries are the entries in insertion order.
	Entries []OrderedEntry
	// Weak reports that keys are held weakly.
	Weak bool
}
