package vm

// Prop stores an object's named own property.
type Prop struct {
	// Key is the property's atom key.
	Key Atom
	// Value is the property's value, unused for an accessor.
	Value Value
	// Flags is the property's attribute flags.
	Flags PropFlags
	// Getter is the accessor's getter, or nil.
	Getter *Value
	// Setter is the accessor's setter, or nil.
	Setter *Value
}
