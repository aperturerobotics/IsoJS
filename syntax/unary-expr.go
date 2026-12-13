package syntax

// UnaryExpr represents a prefix unary operator.
type UnaryExpr struct {
	Op   TokenKind
	Arg  Expr
	Span Span
}

func (n *UnaryExpr) GetSpan() Span { return n.Span }

func (n *UnaryExpr) exprNode() {}
