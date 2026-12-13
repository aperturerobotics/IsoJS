package syntax

// MetaPropExpr represents new.target or import.meta.
type MetaPropExpr struct {
	Meta string
	Prop string
	Span Span
}

func (n *MetaPropExpr) GetSpan() Span { return n.Span }

func (n *MetaPropExpr) exprNode() {}
