package syntax

// TSInstantiationExpr represents "expr<TypeArgs>".
type TSInstantiationExpr struct {
	// Expr is the wrapped expression.
	Expr Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *TSInstantiationExpr) GetSpan() Span { return n.Span }

func (n *TSInstantiationExpr) exprNode() {}
