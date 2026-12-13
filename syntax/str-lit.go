package syntax

// StrLit represents a string literal.
type StrLit struct {
	// Value is the decoded string value.
	Value string
	// Raw is the literal source text including quotes.
	Raw string
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *StrLit) GetSpan() Span { return n.Span }

func (n *StrLit) exprNode() {}
