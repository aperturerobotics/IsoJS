package sessions

// ClosureData represents a JS closure object.
type ClosureData struct {
	// Proto is the function the closure runs.
	Proto *FuncProto
	// This is the receiver the closure captured.
	This Value
}
