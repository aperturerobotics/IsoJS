package core

import "fmt"

// Failure represents a typed runtime failure raised by a host component or encoder.
type Failure struct {
	// Kind is the error name; empty means a plain error.
	Kind string
	// Message is the failure message.
	Message string
}

// Error implements the error interface.
func (f Failure) Error() string {
	if f.Kind == "" {
		return f.Message
	}
	return fmt.Sprintf("%s: %s", f.Kind, f.Message)
}

// MessageString returns the failure message.
func (f Failure) MessageString() string { return f.Message }
