package syntax

// NullLit represents null.
type NullLit struct {
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *NullLit) GetSpan() Span { return n.Span }

func (n *NullLit) exprNode() {}
