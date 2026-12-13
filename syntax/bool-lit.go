package syntax

// BoolLit represents true or false.
type BoolLit struct {
	Value bool
	Span  Span
}

func (n *BoolLit) GetSpan() Span { return n.Span }

func (n *BoolLit) exprNode() {}
