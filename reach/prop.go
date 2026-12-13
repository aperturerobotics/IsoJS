package reach

// Prop is an own property entry on a heap object.
type Prop struct {
	// Key is the property key.
	Key Atom
	// Value is the property value.
	Value Value
}
