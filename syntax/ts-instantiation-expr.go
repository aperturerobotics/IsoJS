package syntax

// TSInstantiationExpr represents "expr<TypeArgs>".
type TSInstantiationExpr struct {
	Expr Expr
	Span Span
}

func (n *TSInstantiationExpr) GetSpan() Span { return n.Span }

func (n *TSInstantiationExpr) exprNode() {}
