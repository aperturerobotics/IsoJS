package snapshot

// BoundFunc holds target, receiver, and bound arguments for Function.prototype.bind.
type BoundFunc struct {
	Target Value
	This   Value
	Args   []Value
}
