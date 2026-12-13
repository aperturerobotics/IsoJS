package syntax

// NumLit represents a numeric literal.
type NumLit struct {
	Value float64
	Raw   string
	Span  Span
}

func (n *NumLit) GetSpan() Span { return n.Span }

func (n *NumLit) exprNode() {}
