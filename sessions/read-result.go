package sessions

// ReadResult is the outcome of reading a property or element from an object.
type ReadResult struct {
	IsGetter bool
	Val      Value
}
