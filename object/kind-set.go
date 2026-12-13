package object

// KindSet is a Set's entries.
type KindSet struct {
	// Map holds the entries in insertion order.
	Map *OrderedMap
}

func (*KindSet) isKind() {}
