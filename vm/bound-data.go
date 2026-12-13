package vm

// BoundData holds the target callable, bound receiver, and prepended arguments.
type BoundData struct {
	Target Value
	This   Value
	Args   []Value
}
