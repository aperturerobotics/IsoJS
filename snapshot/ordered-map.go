package snapshot

// OrderedMap preserves insertion order for JS Map/Set/WeakMap/WeakSet objects.
type OrderedMap struct {
	Entries []OrderedEntry
	Weak    bool
}
