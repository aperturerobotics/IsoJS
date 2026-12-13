package bytecode

import (
	"github.com/aperturerobotics/isojs/value"
)

// TemplateSite holds the cooked and raw constant values for a tagged template literal.
type TemplateSite struct {
	// Cooked holds the cooked value of each string part.
	Cooked []value.Value
	// Raw holds the raw value of each string part.
	Raw []value.Value
}
