package ops

// MapKey identifies a Map or Set key under SameValueZero.
type MapKey struct {
	Kind MapKeyKind
	Bool bool
	Bits uint64
	Atom Atom
	ID   ID
}
