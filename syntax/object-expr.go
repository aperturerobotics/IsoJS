package syntax

// ObjectExpr represents an object literal.
type ObjectExpr struct {
	Props []ObjectProp
	Span  Span
}

func (n *ObjectExpr) GetSpan() Span { return n.Span }

func (n *ObjectExpr) exprNode() {}
