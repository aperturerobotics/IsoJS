package syntax

// ThisExpr represents this.
type ThisExpr struct {
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ThisExpr) GetSpan() Span { return n.Span }

func (n *ThisExpr) exprNode() {}
