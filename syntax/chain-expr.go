package syntax

// ChainExpr wraps an optional chaining expression.
type ChainExpr struct {
	// Expr is the wrapped expression.
	Expr Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ChainExpr) GetSpan() Span { return n.Span }

func (n *ChainExpr) exprNode() {}
