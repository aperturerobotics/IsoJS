package host

// BoundFn is the payload of a function made by Function.prototype.bind.
type BoundFn struct {
	Target ID
	This   Value
	Args   []Value
}
