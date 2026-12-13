package syntax

// PrivateIdentExpr represents #name in expression position.
type PrivateIdentExpr struct {
	// Name is the private name without the leading #.
	Name string
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *PrivateIdentExpr) GetSpan() Span { return n.Span }

func (n *PrivateIdentExpr) exprNode() {}
