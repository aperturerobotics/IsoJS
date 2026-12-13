package syntax

// SpreadExpr represents ...arg in array literals, call arguments, or object literals.
type SpreadExpr struct {
	// Arg is the expression being spread.
	Arg Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *SpreadExpr) GetSpan() Span { return n.Span }

func (n *SpreadExpr) exprNode() {}
