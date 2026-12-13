package syntax

// ParenExpr represents a parenthesized expression.
type ParenExpr struct {
	// Expr is the wrapped expression.
	Expr Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ParenExpr) GetSpan() Span { return n.Span }

func (n *ParenExpr) exprNode() {}
