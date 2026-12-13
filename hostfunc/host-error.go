package hostfunc

import (
	"fmt"
)

// HostError represents an error crossing the host boundary, with its standard name,
// message, optional cause, and own properties.
type HostError struct {
	// Name is the error constructor name.
	Name HostString
	// Message is the error message.
	Message HostString
	// Cause is the error cause, or nil when there is none.
	Cause *HostValue
	// Fields holds extra properties of the error.
	Fields []HostProperty
}

// NewHostError constructs an Error with the given message.
func NewHostError(message string) *HostError {
	return NamedHostError("Error", message)
}

// WithCause attaches a cause value to the error and returns the receiver.
func (e *HostError) WithCause(cause HostValue) *HostError {
	c := cause
	e.Cause = &c
	return e
}

// WithField appends an own property to the error and returns the receiver.
func (e *HostError) WithField(key string, value HostValue) *HostError {
	e.Fields = append(e.Fields, HostProperty{Key: NewHostString(key), Value: value})
	return e
}

// Error implements the error interface.
func (e *HostError) Error() string {
	if e.Message.EqualStr("") {
		return e.Name.String()
	}
	return fmt.Sprintf("%s: %s", e.Name, e.Message)
}
