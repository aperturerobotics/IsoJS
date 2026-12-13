package vm

// Capture describes how a closure captures a variable from its enclosing frame.
type Capture struct {
	Local bool
	Index uint32
}
