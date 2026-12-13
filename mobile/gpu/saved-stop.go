package gpu

// SavedStop records a single persisted canvas stop for snapshot restoration.
type SavedStop struct {
	// Kind says whose error stopped the canvas.
	Kind GpuErrorKind
	// Message is the error's message.
	Message string
}
