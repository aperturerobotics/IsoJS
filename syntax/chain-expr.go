package syntax

// ChainExpr wraps an optional chaining expression.
type ChainExpr struct {
	Expr Expr
	Span Span
}

func (n *ChainExpr) GetSpan() Span { return n.Span }

func (n *ChainExpr) exprNode() {}
