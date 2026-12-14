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
