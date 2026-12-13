package strbuiltin

// JSError is a thrown ECMAScript error.
type JSError struct {
	Name    string
	Message string
}

// Error implements error.
func (e *JSError) Error() string {
	if e.Message == "" {
		return e.Name
	}
	return e.Name + ": " + e.Message
}
