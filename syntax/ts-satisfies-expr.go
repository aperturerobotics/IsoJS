package syntax

// TSSatisfiesExpr represents "expr satisfies Type".
type TSSatisfiesExpr struct {
	// Expr is the wrapped expression.
	Expr Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *TSSatisfiesExpr) GetSpan() Span { return n.Span }

func (n *TSSatisfiesExpr) exprNode() {}
