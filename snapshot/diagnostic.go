package snapshot

import (
	"fmt"
)

// Diagnostic reports a structured compilation or runtime error.
type Diagnostic struct {
	// Kind classifies the error.
	Kind DiagnosticKind
	// Message describes the error.
	Message string
	// Location is the source position, when known.
	Location string
	// Suggestions are optional hints for fixing the error.
	Suggestions []string
}

// Error formats the diagnostic as "Kind: Message".
func (d *Diagnostic) Error() string {
	return fmt.Sprintf("%s: %s", d.Kind, d.Message)
}
