package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Step is where a visit is: before its container, or in its container's
// loop, waiting for the child at Index. Target is the container, Out what
// the visit builds, Len an array's length, and Names an object's keys.
type Step struct {
	Kind   StepKind
	Target value.Value
	Out    value.Id
	Len    uint32
	Names  []value.Value
	Index  uint32
}
