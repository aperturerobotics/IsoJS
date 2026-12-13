package object

// Thrown records where the run first saw a value thrown, and the program's
// stack there as stack lines.
type Thrown struct {
	Offset *uint32
	Source uint32
	Trace  *string
}

// Clone returns a deep copy of t, or nil for nil.
func (t *Thrown) Clone() *Thrown {
	if t == nil {
		return nil
	}
	c := *t
	c.Offset = clonePtr(t.Offset)
	c.Trace = clonePtr(t.Trace)
	return &c
}
