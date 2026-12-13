package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Step is where a visit is: before its container, or in its container's
// loop, waiting for the child at Index. Target is the container, Out what
// the visit builds, Len an array's length, and Names an object's keys.
type Step struct {
	// Kind tells where the visit is.
	Kind StepKind
	// Target is the container the visit loops over.
	Target value.Value
	// Out is the object the visit builds.
	Out value.Id
	// Len is the length of the array the visit loops over.
	Len uint32
	// Names are the keys of the object the visit loops over.
	Names []value.Value
	// Index is the index of the child the visit waits for.
	Index uint32
}
