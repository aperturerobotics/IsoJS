package core

// Handler records an exception handler frame on the VM.
type Handler struct {
	PC uint32
	SP uint32
}
