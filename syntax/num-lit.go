package syntax

// NumLit represents a numeric literal.
type NumLit struct {
	// Value is the numeric value.
	Value float64
	// Raw is the literal source text.
	Raw string
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *NumLit) GetSpan() Span { return n.Span }

func (n *NumLit) exprNode() {}
