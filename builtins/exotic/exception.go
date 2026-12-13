package exotic

import (
	"fmt"
)

// Exception represents a thrown runtime error value.
type Exception struct {
	// Name is the error constructor name, such as TypeError.
	Name string
	// Message is the error message.
	Message string
	// Target is the value the failed operation was applied to, when there is one.
	Target Value
	// Key is the property name involved in the failure, when there is one.
	Key Atom
}

// Error implements the error interface.
func (e *Exception) Error() string {
	return fmt.Sprintf("%s: %s", e.Name, e.Message)
}
