package rt

// JSError represents a thrown JavaScript error value.
type JSError struct {
	// Name is the error's name, such as TypeError.
	Name string
	// Message is the error's message.
	Message string
	// ObjID is the id of the heap Error object.
	ObjID Id
}

// Error implements the Go error interface.
func (e *JSError) Error() string {
	if e.Message == "" {
		return e.Name
	}
	return e.Name + ": " + e.Message
}
