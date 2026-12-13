package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Read is what an instruction's read found: a value, or, when IsGetter is
// set, the program getter it must call.
type Read struct {
	Value    value.Value
	Getter   value.Value
	IsGetter bool
}
