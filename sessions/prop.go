package sessions

// Prop is a single property slot on an object.
type Prop struct {
	// Key is the property key.
	Key Atom
	// Flags are the property's descriptor bits.
	Flags uint8
	// Val is the value of a data property.
	Val Value
	// Getter is the getter of an accessor property.
	Getter Value
	// Setter is the setter of an accessor property.
	Setter Value
}
