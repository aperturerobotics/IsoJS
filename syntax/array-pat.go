package syntax

// ArrayPat represents an array destructuring pattern (nil element is a hole).
type ArrayPat struct {
	// Elems lists the elements in source order, with nil for holes.
	Elems []Pat
	// Rest is the trailing rest element, or nil.
	Rest *RestPat
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ArrayPat) GetSpan() Span { return n.Span }

func (n *ArrayPat) patNode() {}
