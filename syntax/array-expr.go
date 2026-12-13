package syntax

// ArrayExpr represents an array literal (nil element represents an elision/hole).
type ArrayExpr struct {
	// Elems lists the elements in source order, with nil for holes.
	Elems []Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ArrayExpr) GetSpan() Span { return n.Span }

func (n *ArrayExpr) exprNode() {}
