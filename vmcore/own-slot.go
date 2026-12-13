package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// OwnSlot is an own property as a descriptor shows it.
type OwnSlot struct {
	// Accessor is set for an accessor property, whose halves are Get and Set.
	Accessor     bool
	Value        value.Value
	Get, Set     value.Value
	Writable     bool
	Enumerable   bool
	Configurable bool
}
