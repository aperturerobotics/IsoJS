package host

// Thrown is a JS exception propagating through Go code, with where it was thrown.
type Thrown struct {
	Value   Value
	Site    CallSite
	HasSite bool
	// Trace is the rendered stack, when one was captured.
	Trace string
}

// Error implements error.
func (t *Thrown) Error() string {
	if t.Trace != "" {
		return t.Trace
	}
	return "uncaught exception"
}
