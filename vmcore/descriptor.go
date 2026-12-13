package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Descriptor is a property descriptor a program gave, as ToPropertyDescriptor
// makes it: a field is non-nil when the descriptor has it.
type Descriptor struct {
	// Value is the descriptor's value field.
	Value *value.Value
	// Writable is the descriptor's writable field.
	Writable *bool
	// Get is the descriptor's get field.
	Get *value.Value
	// Set is the descriptor's set field.
	Set *value.Value
	// Enumerable is the descriptor's enumerable field.
	Enumerable *bool
	// Configurable is the descriptor's configurable field.
	Configurable *bool
}

// IsAccessor reports whether d describes an accessor: it has get or set.
func (d Descriptor) IsAccessor() bool { return d.Get != nil || d.Set != nil }

// IsData reports whether d describes a data property: it has value or
// writable.
func (d Descriptor) IsData() bool { return d.Value != nil || d.Writable != nil }
