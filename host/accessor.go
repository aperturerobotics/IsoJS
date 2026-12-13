package host

// Accessor is the getter and setter of an accessor property; either may be
// undefined.
type Accessor struct {
	Get Value
	Set Value
}
