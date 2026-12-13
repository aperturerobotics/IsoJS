package rt

// JSError represents a thrown JavaScript error value.
type JSError struct {
	Name    string
	Message string
	ObjID   Id
}

// Error implements the Go error interface.
func (e *JSError) Error() string {
	if e.Message == "" {
		return e.Name
	}
	return e.Name + ": " + e.Message
}
