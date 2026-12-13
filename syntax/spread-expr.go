package syntax

// SpreadExpr represents ...arg in array literals, call arguments, or object literals.
type SpreadExpr struct {
	Arg  Expr
	Span Span
}

func (n *SpreadExpr) GetSpan() Span { return n.Span }

func (n *SpreadExpr) exprNode() {}
