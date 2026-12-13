package gpu

// PresentFailure records a background presentation failure for a canvas key.
type PresentFailure struct {
	// Key is the canvas key whose presentation failed.
	Key string
	// Reason is why the presentation failed.
	Reason string
}
