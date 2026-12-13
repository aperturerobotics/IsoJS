package syntax

// ObjectPat represents an object destructuring pattern.
type ObjectPat struct {
	Props []ObjectPatProp
	Rest  *RestPat
	Span  Span
}

func (n *ObjectPat) GetSpan() Span { return n.Span }

func (n *ObjectPat) patNode() {}
