package syntax

// ArrayPat represents an array destructuring pattern (nil element is a hole).
type ArrayPat struct {
	Elems []Pat
	Rest  *RestPat
	Span  Span
}

func (n *ArrayPat) GetSpan() Span { return n.Span }

func (n *ArrayPat) patNode() {}
