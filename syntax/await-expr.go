package syntax

// AwaitExpr represents await arg.
type AwaitExpr struct {
	Arg  Expr
	Span Span
}

func (n *AwaitExpr) GetSpan() Span { return n.Span }

func (n *AwaitExpr) exprNode() {}
