package syntax

// UpdateExpr represents prefix or postfix ++ / --.
type UpdateExpr struct {
	Op     TokenKind
	Arg    Expr
	Prefix bool
	Span   Span
}

func (n *UpdateExpr) GetSpan() Span { return n.Span }

func (n *UpdateExpr) exprNode() {}
