package sessions

// ProgramOptions configures a new Session or LiveSession.
type ProgramOptions struct {
	Limits   *Limits
	Metadata map[string]string
}
