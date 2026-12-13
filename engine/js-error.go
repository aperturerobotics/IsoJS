package engine

import (
	"github.com/aperturerobotics/isojs/vm"
)

// JSError wraps a thrown or rejected JavaScript error value so callers can
// inspect the raw VM value (name, message, stack) alongside the formatted text.
type JSError struct {
	// Value is the thrown JavaScript value.
	Value vm.Value
	// Name is the error name.
	Name string
	// Message is the error message.
	Message string
	// Stack is the error stack text.
	Stack string
}

// Error formats the error as name and message.
func (e *JSError) Error() string {
	if e.Name != "" && e.Message != "" {
		return e.Name + ": " + e.Message
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Name != "" {
		return e.Name
	}
	return "Error"
}
