package mobilegpu

// PresentFailure records a canvas key and its surface failure reason.
type PresentFailure struct {
	// Key is the canvas key.
	Key string
	// Reason is the failure message.
	Reason string
}
