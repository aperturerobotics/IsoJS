package rt

// MapKey is a canonical comparable key for Map, Set, WeakMap, and WeakSet tables.
type MapKey struct {
	// Kind is the kind of the keyed value.
	Kind ValueKind
	// Bool holds a boolean key.
	Bool bool
	// Num holds the bits of a number key, with NaN canonicalized and -0 folded
	// into +0.
	Num uint64
	// Str holds the text of a string key, or the decimal digits of a BigInt key.
	Str string
	// Sym holds a symbol key.
	Sym uint32
	// Obj holds an object key.
	Obj Id
}
