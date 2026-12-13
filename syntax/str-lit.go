package syntax

// StrLit represents a string literal.
type StrLit struct {
	Value string
	Raw   string
	Span  Span
}

func (n *StrLit) GetSpan() Span { return n.Span }

func (n *StrLit) exprNode() {}
