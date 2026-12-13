package host

// PropEntry is one own property of an object.
type PropEntry struct {
	// Key is the property key.
	Key Atom
	// Value is the property value for a data property.
	Value Value
	// Flags are the attribute flags.
	Flags PropFlags
	// Accessor is the getter and setter pair of an accessor property.
	Accessor *Accessor
}
