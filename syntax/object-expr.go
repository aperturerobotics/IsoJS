package syntax

// ObjectExpr represents an object literal.
type ObjectExpr struct {
	// Props lists the properties in source order.
	Props []ObjectProp
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ObjectExpr) GetSpan() Span { return n.Span }

func (n *ObjectExpr) exprNode() {}
