package syntax

// SeqExpr represents a comma-separated sequence expression.
type SeqExpr struct {
	Exprs []Expr
	Span  Span
}

func (n *SeqExpr) GetSpan() Span { return n.Span }

func (n *SeqExpr) exprNode() {}
