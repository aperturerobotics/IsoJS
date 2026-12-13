package sessions

// ClosureData represents a JS closure object.
type ClosureData struct {
	Proto *FuncProto
	This  Value
}
