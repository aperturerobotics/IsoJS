package object

// KindWeakSet is a WeakSet's entries.
type KindWeakSet struct {
	// Map holds the entries.
	Map *OrderedMap
}

func (*KindWeakSet) isKind() {}
