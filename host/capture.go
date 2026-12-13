package host

// Capture is one variable a closure captures when it is made.
type Capture struct {
	// Kind selects a local variable or an enclosing function's upvalue.
	Kind CaptureKind
	// Index is the local slot or upvalue index.
	Index uint32
}
