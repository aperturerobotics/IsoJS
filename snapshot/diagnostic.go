package snapshot

import (
	"fmt"
)

// Diagnostic reports a structured compilation or runtime error.
type Diagnostic struct {
	Kind        DiagnosticKind
	Message     string
	Location    string
	Suggestions []string
}

func (d *Diagnostic) Error() string {
	return fmt.Sprintf("%s: %s", d.Kind, d.Message)
}
