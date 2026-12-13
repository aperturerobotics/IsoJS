package snapshot

// SavedStr represents a serialized string table entry.
type SavedStr struct {
	// Text is the string content.
	Text string
	// Builder reports that the string is a string builder buffer.
	Builder bool
	// Builtin reports that the string belongs to the baseline.
	Builtin bool
}
