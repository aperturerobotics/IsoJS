package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Read is what an instruction's read found: a value, or, when IsGetter is
// set, the program getter it must call.
type Read struct {
	// Value is the value read, unless IsGetter is set.
	Value value.Value
	// Getter is the program getter the read must call, when IsGetter is set.
	Getter value.Value
	// IsGetter is set when the property read is a program getter.
	IsGetter bool
}
