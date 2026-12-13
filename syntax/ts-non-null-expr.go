package syntax

// TSNonNullExpr represents "expr!".
type TSNonNullExpr struct {
	// Expr is the wrapped expression.
	Expr Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *TSNonNullExpr) GetSpan() Span { return n.Span }

func (n *TSNonNullExpr) exprNode() {}
