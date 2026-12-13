package host

// Capture is one variable a closure captures when it is made.
type Capture struct {
	Kind  CaptureKind
	Index uint32
}
