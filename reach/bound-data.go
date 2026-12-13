package reach

// BoundData holds references owned by a bound function object.
type BoundData struct {
	// Target is the function the bound function calls.
	Target Value
	// This is the receiver the bound function passes.
	This Value
	// Args is the leading arguments the bound function passes.
	Args []Value
}
