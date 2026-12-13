package object

import (
	"slices"

	"github.com/aperturerobotics/isojs/value"
)

// Combinator is the shared state of a Promise.all-family combinator.
type Combinator struct {
	// Kind is which combinator this is.
	Kind CombKind
	// Promise is the promise the combinator settles.
	Promise value.Id
	// Values holds the outcome recorded for each input, by input index.
	Values []value.Value
	// Remaining is how many inputs have yet to settle.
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
