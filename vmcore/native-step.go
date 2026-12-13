package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// NativeStep is a native frame step's outcome.
type NativeStep struct {
	Kind  NativeStepKind
	Value value.Value
	Argc  int
}
