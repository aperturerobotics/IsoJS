package run

// Outcome is what a run reports: its result or error, warnings, logs, and metadata.
type Outcome struct {
	Result    *Data
	Err       *Diagnostic
	Warnings  []Diagnostic
	Logs      []HostString
	Truncated bool
	Metadata  Data
}

// IsOK reports whether the run produced a result.
func (o Outcome) IsOK() bool { return o.Err == nil }
