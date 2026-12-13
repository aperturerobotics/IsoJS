package syntax

// PrivateIdentExpr represents #name in expression position.
type PrivateIdentExpr struct {
	Name string
	Span Span
}

func (n *PrivateIdentExpr) GetSpan() Span { return n.Span }

func (n *PrivateIdentExpr) exprNode() {}
