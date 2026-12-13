package live

import (
	"fmt"
)

// LiveExit describes the termination reason for a live program run.
type LiveExit struct {
	Kind   LiveExitKind
	Detail string
}

// String formats the exit reason for diagnostic logging.
func (e LiveExit) String() string {
	if e.Detail == "" {
		return e.Kind.String()
	}
	return fmt.Sprintf("%s(%s)", e.Kind.String(), e.Detail)
}
