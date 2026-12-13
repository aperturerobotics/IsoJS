package gpu

// SavedStop stores a snapshot-serializable stop error.
type SavedStop struct {
	// Kind says whose error stopped the canvas.
	Kind ErrorKind
	// Message is the error's message.
	Message string
}
