package sessions

// ProgramOptions configures a new Session or LiveSession.
type ProgramOptions struct {
	// Limits is the limits for this program, or nil to use the runtime's.
	Limits *Limits
	// Metadata is the key and value strings to attach to the program.
	Metadata map[string]string
}
