package syntax

// NewExpr represents a new expression.
type NewExpr struct {
	// Callee is the expression being called.
	Callee Expr
	// Args lists the argument expressions in order.
	Args []Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *NewExpr) GetSpan() Span { return n.Span }

func (n *NewExpr) exprNode() {}
