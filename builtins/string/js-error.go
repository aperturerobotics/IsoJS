package strbuiltin

// JSError is a thrown ECMAScript error.
type JSError struct {
	// Name is the error's class name, such as TypeError.
	Name string
	// Message is the error's message text.
	Message string
}
