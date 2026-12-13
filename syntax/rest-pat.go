package syntax

// RestPat represents "...arg" in an array/object pattern or parameter list.
type RestPat struct {
	// Arg is the pattern the rest element binds.
	Arg Pat
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *RestPat) GetSpan() Span { return n.Span }

func (n *RestPat) patNode() {}
