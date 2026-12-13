package exotic

import (
	"fmt"
)

// Exception represents a thrown runtime error value.
type Exception struct {
	Name    string
	Message string
	Target  Value
	Key     Atom
}

// Error implements the error interface.
func (e *Exception) Error() string {
	return fmt.Sprintf("%s: %s", e.Name, e.Message)
}
