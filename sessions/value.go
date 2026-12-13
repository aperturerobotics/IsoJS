package sessions

// Value is the internal tagged VM value representation.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	ID   uint32
}
