package ops

// ThrownError carries a thrown program value as a Go error.
type ThrownError struct {
	// Val is the thrown value.
	Val  Value
	Kind ErrorKind
	Site Site
	// Msg is the message of an error the operations raised themselves.
	Msg string
}

// Error implements error.
func (e *ThrownError) Error() string {
	if e.Msg == "" {
		return "uncaught exception"
	}
	return e.Kind.name() + ": " + e.Msg
}
