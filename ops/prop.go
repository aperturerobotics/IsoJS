package ops

// Prop is one own property.
type Prop struct {
	// Key is the property's key.
	Key Atom
	// Val is the property's value.
	Val Value
	// Flags holds the property's attribute bits.
	Flags uint8
}
