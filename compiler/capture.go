package compiler

// Capture describes one captured upvalue slot in a function prototype.
type Capture struct {
	// Kind says whether the source is a cell local or an upvalue of the enclosing function.
	Kind CaptureKind
	// Index is the local slot or upvalue index in the enclosing function.
	Index uint32
}
