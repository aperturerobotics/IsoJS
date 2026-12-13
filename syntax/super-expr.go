package syntax

// SuperExpr represents super.
type SuperExpr struct {
	Span Span
}

func (n *SuperExpr) GetSpan() Span { return n.Span }

func (n *SuperExpr) exprNode() {}
