package core

// Handler records an exception handler frame on the VM.
type Handler struct {
	// PC is the handler's program counter, or ThrewPC when a native conversion
	// catches the throw.
	PC uint32
	// SP is the stack height, relative to the frame base, that the handler
	// restores.
	SP uint32
}
