package syntax

// IdentExpr represents an identifier reference in expression position.
type IdentExpr struct {
	// Name is the identifier text.
	Name string
	// SymbolID is the resolved binding, or NoSymbol for a global reference.
	SymbolID SymbolID
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *IdentExpr) GetSpan() Span { return n.Span }

func (n *IdentExpr) exprNode() {}
