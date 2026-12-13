package object

// KindMap is a Map's entries.
type KindMap struct {
	// Map holds the entries in insertion order.
	Map *OrderedMap
}

func (*KindMap) isKind() {}
