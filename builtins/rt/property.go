package rt

// Property represents an own property slot on an Object.
type Property struct {
	// Key is the property key.
	Key string
	// Value is the value of a data property.
	Value Value
	// Get is the getter of an accessor property.
	Get Value
	// Set is the setter of an accessor property.
	Set Value
	// Flags holds the attribute flags, including PropAccessor for an accessor.
	Flags PropFlags
}
