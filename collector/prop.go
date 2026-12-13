package collector

// Prop is an object property keyed by an interned Atom.
type Prop struct {
	// Key is the property name.
	Key Atom
	// Val is the property value.
	Val Value
}
