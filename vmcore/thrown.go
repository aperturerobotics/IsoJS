package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Thrown carries a thrown program value through Go code as an error.
type Thrown struct {
	// Value is the program value that was thrown.
	Value value.Value
}

// Error describes the thrown value for Go diagnostics.
func (t *Thrown) Error() string {
	return "isojs: thrown " + t.Value.String()
}
