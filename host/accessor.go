package host

// Accessor is the getter and setter of an accessor property; either may be
// undefined.
type Accessor struct {
	// Get is the getter function, or undefined.
	Get Value
	// Set is the setter function, or undefined.
	Set Value
}
