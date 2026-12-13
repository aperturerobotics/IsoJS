package syntax

// NewExpr represents a new expression.
type NewExpr struct {
	Callee Expr
	Args   []Expr
	Span   Span
}

func (n *NewExpr) GetSpan() Span { return n.Span }

func (n *NewExpr) exprNode() {}
