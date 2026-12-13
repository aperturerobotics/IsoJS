package object

// KindWeakMap is a WeakMap's entries.
type KindWeakMap struct {
	// Map holds the entries.
	Map *OrderedMap
}

func (*KindWeakMap) isKind() {}
