package rt

// MapKey is a canonical comparable key for Map, Set, WeakMap, and WeakSet tables.
type MapKey struct {
	Kind ValueKind
	Bool bool
	Num  uint64
	Str  string
	Sym  uint32
	Obj  Id
}
