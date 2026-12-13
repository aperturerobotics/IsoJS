package vm

// Handler is an active try/catch or try/finally region: where to jump and the stack height to restore.
type Handler struct {
	PC uint32
	SP uint32
}
