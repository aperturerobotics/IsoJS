package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// Accessor holds an accessor property's getter and setter; a missing half is
// undefined.
type Accessor struct {
	Get value.Value
	Set value.Value
}
