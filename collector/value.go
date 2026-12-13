package collector

// Value represents a tagged VM value.
type Value struct {
	// Kind says which kind of value this is.
	Kind ValueKind
	// ID is the object, string or BigInt id.
	ID uint32
	// OnHeap reports whether a BigInt lives on the heap; only meaningful for ValueBig.
	OnHeap bool
}
