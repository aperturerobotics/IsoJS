package run

// Handler is a throw handler: where a frame continues (PC) and the stack depth, relative to the frame's
// base, it unwinds to (SP) when a call it made throws.
type Handler struct {
	// PC is the instruction the frame continues at after a throw.
	PC uint32
	// SP is the stack depth, relative to the frame's base, the unwind restores.
	SP uint32
}
