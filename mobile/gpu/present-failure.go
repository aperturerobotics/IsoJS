package gpu

// PresentFailure records a background presentation failure for a canvas key.
type PresentFailure struct {
	Key    string
	Reason string
}
