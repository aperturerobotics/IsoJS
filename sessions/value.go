package sessions

// Value is the internal tagged VM value representation.
type Value struct {
	// Kind selects which of the other fields holds the value.
	Kind ValueKind
	// Bool is the value of a boolean.
	Bool bool
	// Num is the value of a number.
	Num float64
	// ID is the object, string, symbol or BigInt id of a reference value.
	ID uint32
}
