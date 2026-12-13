package engine

import (
	"github.com/aperturerobotics/isojs/vm"
)

// JSError wraps a thrown or rejected JavaScript error value so callers can
// inspect the raw VM value (name, message, stack) alongside the formatted text.
type JSError struct {
	Value   vm.Value
	Name    string
	Message string
	Stack   string
}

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
