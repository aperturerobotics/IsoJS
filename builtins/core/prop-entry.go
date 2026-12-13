package core

// PropEntry stores a single own property on an object.
type PropEntry struct {
	Key   Atom
	Value Value
	Flags uint8
}
