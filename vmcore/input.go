package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Input is a native frame step's input.
type Input struct {
	Kind  InputKind
	Value value.Value
}
