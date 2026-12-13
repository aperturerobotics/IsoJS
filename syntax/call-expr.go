package syntax

// CallExpr represents a call expression.
type CallExpr struct {
	Callee   Expr
	Args     []Expr
	Optional bool
	Span     Span
}

func (n *CallExpr) GetSpan() Span { return n.Span }

func (n *CallExpr) exprNode() {}
