package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// OwnSlot is an own property as a descriptor shows it.
type OwnSlot struct {
	// Accessor is set for an accessor property, whose halves are Get and Set.
	Accessor bool
	// Value is the value of a data property.
	Value value.Value
	// Get is the getter half of an accessor property.
	Get value.Value
	// Set is the setter half of an accessor property.
	Set value.Value
	// Writable is set when a data property may be assigned.
	Writable bool
	// Enumerable is set when the property shows in enumeration.
	Enumerable bool
	// Configurable is set when the property may be deleted or redefined.
	Configurable bool
}

// dataAttrs is the writable, enumerable and configurable attributes of a data
// property.
type dataAttrs struct {
	// Writable is set when the property may be assigned.
	Writable bool
	// Enumerable is set when the property shows in enumeration.
	Enumerable bool
	// Configurable is set when the property may be deleted or redefined.
	Configurable bool
}

// allDataAttrs is the attributes of a plain data property: all three set.
var allDataAttrs = dataAttrs{Writable: true, Enumerable: true, Configurable: true}

// attrs returns the slot's writable, enumerable and configurable attributes.
func (s OwnSlot) attrs() dataAttrs {
	return dataAttrs{Writable: s.Writable, Enumerable: s.Enumerable, Configurable: s.Configurable}
}
