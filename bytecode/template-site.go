package bytecode

import (
	"github.com/aperturerobotics/isojs/value"
)

// TemplateSite holds the cooked and raw constant values for a tagged template literal.
type TemplateSite struct {
	Cooked []value.Value
	Raw    []value.Value
}
