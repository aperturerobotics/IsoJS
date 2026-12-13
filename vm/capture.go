package vm

// Capture describes how a closure captures a variable from its enclosing frame.
type Capture struct {
	// Local reports whether the variable is a local of the enclosing frame rather
	// than one it captured itself.
	Local bool
	// Index is the local slot or the enclosing frame's upvalue index.
	Index uint32
}
