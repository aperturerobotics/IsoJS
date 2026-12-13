package syntax

// TSSatisfiesExpr represents "expr satisfies Type".
type TSSatisfiesExpr struct {
	Expr Expr
	Span Span
}

func (n *TSSatisfiesExpr) GetSpan() Span { return n.Span }

func (n *TSSatisfiesExpr) exprNode() {}
