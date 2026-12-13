package syntax

// RegExpLit represents a regular expression literal /pattern/flags.
type RegExpLit struct {
	// Pattern is the regular expression source text.
	Pattern string
	// Flags is the flag letters.
	Flags string
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *RegExpLit) GetSpan() Span { return n.Span }

func (n *RegExpLit) exprNode() {}
