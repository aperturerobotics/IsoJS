package run

// Outcome is what a run reports: its result or error, warnings, logs, and metadata.
type Outcome struct {
	// Result is the value the run produced, or nil when it failed.
	Result *Data
	// Err is the failure, or nil when the run produced a result.
	Err *Diagnostic
	// Warnings are the diagnostics reported alongside the outcome.
	Warnings []Diagnostic
	// Logs are the console lines the run kept.
	Logs []HostString
	// Truncated is true when the output limit cut the result or the logs.
	Truncated bool
	// Metadata is the run's metadata.
	Metadata Data
}

// IsOK reports whether the run produced a result.
func (o Outcome) IsOK() bool { return o.Err == nil }
