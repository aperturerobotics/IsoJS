package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// Accessor holds an accessor property's getter and setter; a missing half is
// undefined.
type Accessor struct {
	// Get is the getter, or undefined for a setter-only property.
	Get value.Value
	// Set is the setter, or undefined for a getter-only property.
	Set value.Value
}
