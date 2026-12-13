package vm

// RuntimeError is a thrown JavaScript value carried through Go code.
type RuntimeError struct {
	// Val is the thrown value.
	Val Value
	// Msg describes Val, for example "TypeError: x is not a function".
	Msg string
}

// Error returns the description of the thrown value.
func (e *RuntimeError) Error() string { return e.Msg }
