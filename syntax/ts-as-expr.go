package syntax

// TSAsExpr represents "expr as Type".
type TSAsExpr struct {
	Expr Expr
	Span Span
}

func (n *TSAsExpr) GetSpan() Span { return n.Span }

func (n *TSAsExpr) exprNode() {}
