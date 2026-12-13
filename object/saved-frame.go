package object

// SavedFrame is a suspended frame and its value stack, owned by the runtime.
type SavedFrame struct {
	// Data is the runtime's frame and value stack.
	Data any
}
