package snapshot

// Handler represents an active exception handler in the VM.
type Handler struct {
	// FrameIdx is the index of the frame that owns the handler.
	FrameIdx uint32
	// CatchPC is the instruction to resume at when an exception is caught.
	CatchPC uint32
	// StackTop is the stack height to restore before resuming.
	StackTop uint32
}
