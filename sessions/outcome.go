package sessions

// Outcome is the result of a durable session call or module evaluation.
type Outcome struct {
	// Value is the value the call returned.
	Value Data
	// Err is the failure that ended the call, or nil on success.
	Err *Diagnostic
	// Warnings is the non-fatal messages for the caller to show.
	Warnings []string
	// Logs is the log lines the call wrote.
	Logs []string
	// Truncated is set when the result or logs were cut short.
	Truncated bool
	// Metadata is a copy of the metadata attached to the session.
	Metadata map[string]string
}
