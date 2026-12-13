package core

// PropEntry stores a single own property on an object.
type PropEntry struct {
	// Key is the property's key atom.
	Key Atom
	// Value is the property's value, or an uninitialized value for a built-in
	// accessor slot.
	Value Value
	// Flags holds the property's writable, enumerable and configurable attribute
	// bits.
	Flags uint8
}
