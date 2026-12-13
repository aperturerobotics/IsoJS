package vmrt

// Handler is a catch target registered by a native frame. SP is relative to
// the frame base.
type Handler struct {
	// PC is the code position the handler continues at.
	PC uint32
	// SP is the stack height to unwind to.
	SP uint32
}
