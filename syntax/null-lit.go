package syntax

// NullLit represents null.
type NullLit struct {
	Span Span
}

func (n *NullLit) GetSpan() Span { return n.Span }

func (n *NullLit) exprNode() {}
