package vmrt

// Handler is a catch target registered by a native frame. SP is relative to
// the frame base.
type Handler struct {
	PC uint32
	SP uint32
}
