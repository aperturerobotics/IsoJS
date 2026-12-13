package vm

// Handler is an active try/catch or try/finally region: where to jump and the stack height to restore.
type Handler struct {
	// PC is the instruction to jump to when an exception is caught.
	PC uint32
	// SP is the operand stack height to restore.
	SP uint32
}
