package syntax

// ThisExpr represents this.
type ThisExpr struct {
	Span Span
}

func (n *ThisExpr) GetSpan() Span { return n.Span }

func (n *ThisExpr) exprNode() {}
