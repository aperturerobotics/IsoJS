package run

// AccessorPair holds an accessor property's getter and setter.
type AccessorPair struct {
	// Get is the getter function, or undefined when the property has none.
	Get Value
	// Set is the setter function, or undefined when the property has none.
	Set Value
}
