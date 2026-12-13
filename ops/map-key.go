package ops

// MapKey identifies a Map or Set key under SameValueZero.
type MapKey struct {
	// Kind tells which of the other fields identifies the key.
	Kind MapKeyKind
	// Bool is the value of a MapKeyBool.
	Bool bool
	// Bits are the float64 bits of a MapKeyNum, with -0 and NaN made canonical.
	Bits uint64
	// Atom is the atom of a MapKeyStr or MapKeySym.
	Atom Atom
	// ID is the heap id of a MapKeyObj, which also keys a BigInt.
	ID ID
}
