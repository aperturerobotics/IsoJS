package syntax

// ParenExpr represents a parenthesized expression.
type ParenExpr struct {
	Expr Expr
	Span Span
}

func (n *ParenExpr) GetSpan() Span { return n.Span }

func (n *ParenExpr) exprNode() {}
