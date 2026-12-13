package strbuiltin

// Property is an own property of an object: a data value or an accessor.
type Property struct {
	// Key is the key of the property.
	Key PropKey
	// Value is the value of a data property.
	Value Value
	// Getter is the getter function of an accessor property, or undefined for a
	// data property.
	Getter Value
	// Writable is whether assignment may change the value.
	Writable bool
	// Enumerable is whether the property appears in enumeration.
	Enumerable bool
	// Configurable is whether the property may be deleted or redefined.
	Configurable bool
}
