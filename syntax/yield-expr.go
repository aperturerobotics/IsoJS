package syntax

// YieldExpr represents yield or yield*.
type YieldExpr struct {
	Arg      Expr
	Delegate bool
	Span     Span
}

func (n *YieldExpr) GetSpan() Span { return n.Span }

func (n *YieldExpr) exprNode() {}
