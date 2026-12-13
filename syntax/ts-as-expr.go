package syntax

// TSAsExpr represents "expr as Type".
type TSAsExpr struct {
	// Expr is the wrapped expression.
	Expr Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *TSAsExpr) GetSpan() Span { return n.Span }

func (n *TSAsExpr) exprNode() {}
