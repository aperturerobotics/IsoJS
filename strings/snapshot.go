package strings

// SavedStr is one string entry serialized in a snapshot.
type SavedStr struct {
	// Text is the string contents.
	Text string
	// Builder reports whether the string was created as an appendable builder.
	Builder bool
	// Builtin reports whether the string was made by built-in setup.
	Builtin bool
}
