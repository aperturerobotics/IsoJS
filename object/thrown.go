package object

// Thrown records where the run first saw a value thrown, and the program's
// stack there as stack lines.
type Thrown struct {
	// Offset is the source offset where the value was first thrown.
	Offset *uint32
	// Source is the index of the loaded module source Offset belongs to.
	Source uint32
	// Trace is the program's stack where the value was first thrown.
	Trace *string
}

// Clone returns a deep copy of t, or nil for nil.
func (t *Thrown) Clone() *Thrown {
	// Copy the struct, then give the copy its own Offset and Trace.
	if t == nil {
		return nil
	}
	c := *t
	c.Offset = clonePtr(t.Offset)
	c.Trace = clonePtr(t.Trace)
	return &c
}
