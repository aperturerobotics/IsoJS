package run

// Handler is a throw handler: where a frame continues (PC) and the stack depth, relative to the frame's
// base, it unwinds to (SP) when a call it made throws.
type Handler struct {
	PC uint32
	SP uint32
}
