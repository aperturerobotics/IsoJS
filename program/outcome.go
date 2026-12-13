package program

// Outcome represents the completed result of a program or session call.
type Outcome struct {
	Value     any
	Err       *Diagnostic
	Warnings  []string
	Logs      []string
	Truncated bool
	Metadata  any
}
