package collector

// Value represents a tagged VM value.
type Value struct {
	Kind   ValueKind
	ID     uint32
	OnHeap bool // Only meaningful for ValueBig.
}
