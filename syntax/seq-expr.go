package syntax

// SeqExpr represents a comma-separated sequence expression.
type SeqExpr struct {
	// Exprs lists the comma-separated expressions.
	Exprs []Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *SeqExpr) GetSpan() Span { return n.Span }

func (n *SeqExpr) exprNode() {}
