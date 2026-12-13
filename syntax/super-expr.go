package syntax

// SuperExpr represents super.
type SuperExpr struct {
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *SuperExpr) GetSpan() Span { return n.Span }

func (n *SuperExpr) exprNode() {}
