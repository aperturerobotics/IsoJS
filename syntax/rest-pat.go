package syntax

// RestPat represents "...arg" in an array/object pattern or parameter list.
type RestPat struct {
	Arg  Pat
	Span Span
}

func (n *RestPat) GetSpan() Span { return n.Span }

func (n *RestPat) patNode() {}
