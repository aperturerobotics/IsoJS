package object

import (
	"slices"

	"github.com/aperturerobotics/isojs/value"
)

// Combinator is the shared state of a Promise.all-family combinator.
type Combinator struct {
	Kind      CombKind
	Promise   value.Id
	Values    []value.Value
	Remaining int
}

// Clone returns a deep copy of c, or nil for nil.
func (c *Combinator) Clone() *Combinator {
	if c == nil {
		return nil
	}
	out := *c
	out.Values = slices.Clone(c.Values)
	return &out
}
