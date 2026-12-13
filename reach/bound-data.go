package reach

// BoundData holds references owned by a bound function object.
type BoundData struct {
	Target Value
	This   Value
	Args   []Value
}
