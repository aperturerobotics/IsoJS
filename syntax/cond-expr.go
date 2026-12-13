package syntax

// CondExpr represents a ternary conditional expression.
type CondExpr struct {
	Test       Expr
	Consequent Expr
	Alternate  Expr
	Span       Span
}

func (n *CondExpr) GetSpan() Span { return n.Span }

func (n *CondExpr) exprNode() {}
