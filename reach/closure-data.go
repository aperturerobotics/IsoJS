package reach

// ClosureData holds references owned by a closure object.
type ClosureData struct {
	// This is the receiver the closure captured.
	This Value
	// Home is the object whose prototype the closure's super refers to.
	Home Value
	// Fields is the value holding the fields a constructor initializes.
	Fields Value
	// Upvals is the cells of the variables the closure captured.
	Upvals []uint32
}
