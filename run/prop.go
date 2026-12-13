package run

// Prop is one own property.
type Prop struct {
	// Key is the property's key atom.
	Key Atom
	// Val is the property's value or, for an accessor, its pair.
	Val Value
	// Flags are the property's flag bits.
	Flags uint8
}
