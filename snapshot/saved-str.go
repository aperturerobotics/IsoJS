package snapshot

// SavedStr represents a serialized string table entry.
type SavedStr struct {
	Text    string
	Builder bool
	Builtin bool
}
