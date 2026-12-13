package syntax

// CallExpr represents a call expression.
type CallExpr struct {
	// Callee is the expression being called.
	Callee Expr
	// Args lists the argument expressions in order.
	Args []Expr
	// Optional reports whether the access uses optional chaining.
	Optional bool
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *CallExpr) GetSpan() Span { return n.Span }

func (n *CallExpr) exprNode() {}
