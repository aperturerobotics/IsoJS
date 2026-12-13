package sessions

// Outcome is the result of a durable session call or module evaluation.
type Outcome struct {
	Value     Data
	Err       *Diagnostic
	Warnings  []string
	Logs      []string
	Truncated bool
	Metadata  map[string]string
}
