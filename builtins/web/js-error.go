package web

// JSError represents a thrown JavaScript error with name and message.
type JSError struct {
	Name    string
	Message string
}

func (e *JSError) Error() string {
	if e.Message == "" {
		return e.Name
	}
	return e.Name + ": " + e.Message
}
