package syntax

// MetaPropExpr represents new.target or import.meta.
type MetaPropExpr struct {
	// Meta is the meta keyword that qualifies the property.
	Meta string
	// Prop is the property name that follows the meta keyword.
	Prop string
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *MetaPropExpr) GetSpan() Span { return n.Span }

func (n *MetaPropExpr) exprNode() {}
