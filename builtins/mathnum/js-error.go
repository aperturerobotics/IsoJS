package builtins

// JSError represents a thrown JavaScript error with its error constructor name and message.
type JSError struct {
	// Kind is the name of the error constructor, such as TypeError.
	Kind string
	// Message is the error message.
	Message string
}

// Error implements the error interface.
func (e *JSError) Error() string {
	return e.Kind + ": " + e.Message
}
