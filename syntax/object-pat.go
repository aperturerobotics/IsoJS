package syntax

// ObjectPat represents an object destructuring pattern.
type ObjectPat struct {
	// Props lists the destructured properties in source order.
	Props []ObjectPatProp
	// Rest is the trailing rest element, or nil.
	Rest *RestPat
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ObjectPat) GetSpan() Span { return n.Span }

func (n *ObjectPat) patNode() {}
