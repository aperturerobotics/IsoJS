package reach

// ClosureData holds references owned by a closure object.
type ClosureData struct {
	This   Value
	Home   Value
	Fields Value
	Upvals []uint32
}
