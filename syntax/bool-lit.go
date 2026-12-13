package syntax

// BoolLit represents true or false.
type BoolLit struct {
	// Value is the boolean value.
	Value bool
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *BoolLit) GetSpan() Span { return n.Span }

func (n *BoolLit) exprNode() {}
