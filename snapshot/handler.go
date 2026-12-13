package snapshot

// Handler represents an active exception handler in the VM.
type Handler struct {
	FrameIdx uint32
	CatchPC  uint32
	StackTop uint32
}
