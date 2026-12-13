package syntax

// TSNonNullExpr represents "expr!".
type TSNonNullExpr struct {
	Expr Expr
	Span Span
}

func (n *TSNonNullExpr) GetSpan() Span { return n.Span }

func (n *TSNonNullExpr) exprNode() {}
