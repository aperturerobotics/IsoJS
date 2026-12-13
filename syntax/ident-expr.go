package syntax

// IdentExpr represents an identifier reference in expression position.
type IdentExpr struct {
	Name     string
	SymbolID SymbolID
	Span     Span
}

func (n *IdentExpr) GetSpan() Span { return n.Span }

func (n *IdentExpr) exprNode() {}
