package builtins

// JSError represents a thrown JavaScript error with its error constructor name and message.
type JSError struct {
	Kind    string
	Message string
}

// Error implements the error interface.
func (e *JSError) Error() string {
	return e.Kind + ": " + e.Message
}
